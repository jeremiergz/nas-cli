package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	apiURL              = "https://api.themoviedb.org/3"
	maxRateLimitRetries = 8
	initialRetryDelay   = time.Second
	maxRetryDelay       = 30 * time.Second
	initialRateInterval = 250 * time.Millisecond
	maxRateInterval     = 5 * time.Second
)

type Service struct {
	apiKey           string
	baseURL          string
	client           *http.Client
	mu               sync.Mutex
	cacheMu          sync.Mutex
	responses        map[string][]byte
	inFlight         map[string]*responseCall
	rateLimitedUntil time.Time
	nextRequestAt    time.Time
	rateInterval     time.Duration
	onRateLimit      func(time.Duration)
}

type responseCall struct {
	done chan struct{}
	body []byte
	err  error
}

func NewService(apiKey string) *Service {
	return &Service{
		apiKey:    apiKey,
		baseURL:   apiURL,
		client:    &http.Client{Timeout: 30 * time.Second},
		responses: make(map[string][]byte),
		inFlight:  make(map[string]*responseCall),
	}
}

func (s *Service) SetRateLimitHandler(handler func(time.Duration)) {
	s.mu.Lock()
	s.onRateLimit = handler
	s.mu.Unlock()
}

// ErrNotFound is returned when TMDB does not know an ID, or no longer does.
var ErrNotFound = errors.New("not found on TMDB")

type Episode struct {
	SeasonNumber  int
	EpisodeNumber int
	AirDate       string
	Name          string
}

func (s *Service) Episodes(ctx context.Context, seriesID string, stored map[int]map[int]struct{}) ([]Episode, error) {
	id, err := strconv.Atoi(seriesID)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("invalid TMDB series ID %q", seriesID)
	}

	var series struct {
		Seasons []struct {
			SeasonNumber int `json:"season_number"`
			EpisodeCount int `json:"episode_count"`
		} `json:"seasons"`
	}
	if err := s.get(ctx, fmt.Sprintf("/tv/%d", id), &series); err != nil {
		return nil, fmt.Errorf("failed to get TMDB series %d: %w", id, err)
	}

	var episodes []Episode
	for _, season := range series.Seasons {
		if season.SeasonNumber == 0 || hasAllEpisodes(stored[season.SeasonNumber], season.EpisodeCount) {
			continue
		}
		var response struct {
			Episodes []struct {
				SeasonNumber  int    `json:"season_number"`
				EpisodeNumber int    `json:"episode_number"`
				AirDate       string `json:"air_date"`
				Name          string `json:"name"`
			} `json:"episodes"`
		}
		path := fmt.Sprintf("/tv/%d/season/%d", id, season.SeasonNumber)
		if err := s.get(ctx, path, &response); err != nil {
			return nil, fmt.Errorf("failed to get TMDB season %d for series %d: %w", season.SeasonNumber, id, err)
		}
		for _, episode := range response.Episodes {
			episodes = append(episodes, Episode{
				SeasonNumber:  episode.SeasonNumber,
				EpisodeNumber: episode.EpisodeNumber,
				AirDate:       episode.AirDate,
				Name:          episode.Name,
			})
		}
	}

	slices.SortFunc(episodes, func(a, b Episode) int {
		if a.SeasonNumber != b.SeasonNumber {
			return a.SeasonNumber - b.SeasonNumber
		}
		return a.EpisodeNumber - b.EpisodeNumber
	})
	return episodes, nil
}

func hasAllEpisodes(stored map[int]struct{}, episodeCount int) bool {
	if episodeCount <= 0 || len(stored) < episodeCount {
		return false
	}
	for episodeNumber := 1; episodeNumber <= episodeCount; episodeNumber++ {
		if _, exists := stored[episodeNumber]; !exists {
			return false
		}
	}
	return true
}

func (s *Service) get(ctx context.Context, path string, output any) error {
	body, err := s.response(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, output); err != nil {
		return fmt.Errorf("failed to decode TMDB response: %w", err)
	}
	return nil
}

func (s *Service) response(ctx context.Context, path string) ([]byte, error) {
	s.cacheMu.Lock()
	if body, ok := s.responses[path]; ok {
		s.cacheMu.Unlock()
		return body, nil
	}
	if call, ok := s.inFlight[path]; ok {
		s.cacheMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("TMDB request wait canceled: %w", ctx.Err())
		case <-call.done:
			return call.body, call.err
		}
	}
	call := &responseCall{done: make(chan struct{})}
	s.inFlight[path] = call
	s.cacheMu.Unlock()

	call.body, call.err = s.request(ctx, path)

	s.cacheMu.Lock()
	if call.err == nil {
		s.responses[path] = call.body
	}
	delete(s.inFlight, path)
	close(call.done)
	s.cacheMu.Unlock()
	return call.body, call.err
}

func (s *Service) request(ctx context.Context, path string) ([]byte, error) {
	targetURL, err := url.JoinPath(s.baseURL, path)
	if err != nil {
		return nil, fmt.Errorf("failed to build TMDB URL: %w", err)
	}
	target, err := url.Parse(targetURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse TMDB URL: %w", err)
	}
	query := target.Query()
	query.Set("api_key", s.apiKey)
	target.RawQuery = query.Encode()

	for attempt := 0; ; attempt++ {
		if err := s.waitForRequest(ctx); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create TMDB request: %w", err)
		}
		req.Header.Set("Accept", "application/json")

		resp, err := s.client.Do(req)
		if err != nil {
			// The URL holds the API key, so only the cause is reported.
			if urlErr, ok := errors.AsType[*url.Error](err); ok {
				err = urlErr.Err
			}
			return nil, fmt.Errorf("failed to request TMDB: %w", err)
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			delay := retryDelay(resp.Header.Get("Retry-After"), attempt)
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
			closeErr := resp.Body.Close()
			if readErr != nil {
				return nil, fmt.Errorf("failed to read TMDB rate-limit response: %w", readErr)
			}
			if closeErr != nil {
				return nil, fmt.Errorf("failed to close TMDB rate-limit response: %w", closeErr)
			}
			s.setRateLimit(delay)
			s.notifyRateLimit(delay)
			if attempt >= maxRateLimitRetries {
				return nil, fmt.Errorf("TMDB returned HTTP %s: %s", resp.Status, string(body))
			}
			continue
		}

		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
			closeErr := resp.Body.Close()
			if readErr != nil {
				return nil, fmt.Errorf("TMDB returned HTTP %s and its error body could not be read: %w", resp.Status, readErr)
			}
			if closeErr != nil {
				return nil, fmt.Errorf("failed to close TMDB error response: %w", closeErr)
			}
			if resp.StatusCode == http.StatusNotFound {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("TMDB returned HTTP %s: %s", resp.Status, string(body))
		}
		body, err := io.ReadAll(resp.Body)
		closeErr := resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read TMDB response: %w", err)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("failed to close TMDB response: %w", closeErr)
		}
		return body, nil
	}
}

func (s *Service) waitForRequest(ctx context.Context) error {
	s.mu.Lock()
	now := time.Now()
	requestAt := now
	if s.rateLimitedUntil.After(requestAt) {
		requestAt = s.rateLimitedUntil
	}
	if s.nextRequestAt.After(requestAt) {
		requestAt = s.nextRequestAt
	}
	if s.rateInterval > 0 {
		s.nextRequestAt = requestAt.Add(s.rateInterval)
	}
	s.mu.Unlock()

	return wait(ctx, time.Until(requestAt))
}

func (s *Service) setRateLimit(delay time.Duration) {
	s.mu.Lock()
	if delay > 0 {
		rateLimitedUntil := time.Now().Add(delay)
		if rateLimitedUntil.After(s.rateLimitedUntil) {
			s.rateLimitedUntil = rateLimitedUntil
		}
	}
	if s.rateInterval == 0 {
		s.rateInterval = initialRateInterval
	} else {
		s.rateInterval = min(s.rateInterval*2, maxRateInterval)
	}
	s.mu.Unlock()
}

func (s *Service) notifyRateLimit(delay time.Duration) {
	s.mu.Lock()
	handler := s.onRateLimit
	s.mu.Unlock()
	if handler != nil {
		handler(delay)
	}
}

func retryDelay(retryAfter string, attempt int) time.Duration {
	if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds >= 0 {
		if seconds >= int(maxRetryDelay/time.Second) {
			return maxRetryDelay
		}
		return min(time.Duration(seconds)*time.Second, maxRetryDelay)
	}
	if retryAt, err := http.ParseTime(retryAfter); err == nil {
		if delay := time.Until(retryAt); delay > 0 {
			return min(delay, maxRetryDelay)
		}
		return 0
	}
	return min(initialRetryDelay<<attempt, maxRetryDelay)
}

func wait(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("TMDB request wait canceled: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

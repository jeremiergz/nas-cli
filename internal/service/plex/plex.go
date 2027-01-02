package plex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Name of the file used to store matching information for TV shows.
	ShowMatchingFileName = ".plexmatch"

	// DefaultConcurrentRequests is how many requests to send at once by default, so that the server is not overwhelmed.
	DefaultConcurrentRequests = 16

	requestTimeout = 30 * time.Second
)

type Service struct {
	apiURL   string
	apiToken string
	client   *http.Client

	librariesMu sync.Mutex
	libraries   []Library
}

func NewService(apiURL, apiToken string) *Service {
	return &Service{
		apiURL:   apiURL,
		apiToken: apiToken,
		client:   &http.Client{Timeout: requestTimeout},
	}
}

// Get requests the given path and decodes the JSON response into output. A nil output ignores the response, as some
// endpoints answer with an empty one.
func (p *Service) Get(ctx context.Context, path string, output any) error {
	targetURL, err := url.JoinPath(p.apiURL, path)
	if err != nil {
		return fmt.Errorf("failed to join URL path: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create HTTP request: %w", err)
	}

	req.Header.Set("X-Plex-Token", p.apiToken)
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to perform HTTP request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("unexpected HTTP status %s for %s", resp.Status, path)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read HTTP response body: %w", err)
	}

	if output == nil {
		return nil
	}

	err = json.Unmarshal(bodyBytes, output)
	if err != nil {
		return fmt.Errorf("failed to unmarshal JSON response: %w", err)
	}

	return nil
}

type LibraryKind string

const (
	LibraryKindAnimes  LibraryKind = "animes"
	LibraryKindMovies  LibraryKind = "movies"
	LibraryKindTVShows LibraryKind = "tvshows"
)

func (k LibraryKind) String() string {
	return string(k)
}

type Library struct {
	ID   int
	Name string
}

type librarySections struct {
	MediaContainer struct {
		Directory []struct {
			Key   string `json:"key"`
			Title string `json:"title"`
		} `json:"Directory"`
	} `json:"MediaContainer"`
}

// Libraries lists the server's library sections. The result is cached for the lifetime of the service.
func (p *Service) Libraries(ctx context.Context) ([]Library, error) {
	p.librariesMu.Lock()
	defer p.librariesMu.Unlock()

	if p.libraries != nil {
		return p.libraries, nil
	}

	var sections librarySections
	if err := p.Get(ctx, "/library/sections", &sections); err != nil {
		return nil, fmt.Errorf("failed to get library sections: %w", err)
	}

	libraries := make([]Library, 0, len(sections.MediaContainer.Directory))
	for _, d := range sections.MediaContainer.Directory {
		id, err := strconv.Atoi(d.Key)
		if err != nil {
			return nil, fmt.Errorf("could not convert library ID to integer: %w", err)
		}

		libraries = append(libraries, Library{
			ID:   id,
			Name: d.Title,
		})
	}

	p.libraries = libraries
	return libraries, nil
}

func (p *Service) LibraryID(ctx context.Context, kind LibraryKind) (int, error) {
	libraries, err := p.Libraries(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to list libraries: %w", err)
	}

	for _, lib := range libraries {
		if strings.ToLower(strings.ReplaceAll(lib.Name, " ", "")) == kind.String() {
			return lib.ID, nil
		}
	}

	return 0, fmt.Errorf("could not find library kind %s", kind)
}

// Scan asks Plex to look for new files in a library. It returns as soon as Plex accepts, without waiting for the scan.
func (p *Service) Scan(ctx context.Context, kind LibraryKind) error {
	id, err := p.LibraryID(ctx, kind)
	if err != nil {
		return err
	}

	return p.Get(ctx, fmt.Sprintf("/library/sections/%d/refresh", id), nil)
}

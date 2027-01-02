package upload

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/samber/lo"

	"github.com/jeremiergz/nas-cli/internal/service/plex"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

// scanTimeout is how long Plex has to accept a scan. Once uploads are done, the command waits for two scans at most: the
// one in progress and the next one.
const scanTimeout = 10 * time.Second

// scanner asks Plex to scan a library each time a title is complete, so that titles are added in the order of their
// upload. A show is only scanned once, after its last episode.
//
// Requests are sent in the background, one at a time, so that uploads never wait for Plex. Titles completed while Plex is
// answering share the next request. The current one cannot be relied on, as Plex may have started without their files.
type scanner struct {
	service *plex.Service
	library plex.LibraryKind

	requests sync.WaitGroup

	mu       sync.Mutex
	pending  map[string]int  // Number of files left to upload, by title.
	uploaded map[string]bool // Titles with at least one uploaded file.
	waiting  []string        // Complete titles that no request covers yet.
	scanning bool            // Whether requests are being sent.
	failures []error
}

func newScanner(service *plex.Service, library plex.LibraryKind, uploads []*upload) *scanner {
	return &scanner{
		service:  service,
		library:  library,
		pending:  lo.CountValuesBy(uploads, func(u *upload) string { return u.Title }),
		uploaded: map[string]bool{},
	}
}

// uploadDone must be called after each upload, even if it failed: the other files of the title still need a scan.
func (s *scanner) uploadDone(ctx context.Context, title string, succeeded bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pending[title]--
	if succeeded {
		s.uploaded[title] = true
	}
	if s.pending[title] > 0 || !s.uploaded[title] {
		return
	}

	s.waiting = append(s.waiting, title)
	if s.scanning {
		return
	}
	s.scanning = true
	s.requests.Go(func() {
		defer cmdutil.ExitOnPanic()
		for titles := s.next(); len(titles) > 0; titles = s.next() {
			s.scan(ctx, titles)
		}
	})
}

// next returns all the titles that wait for a scan, as a single one finds them all.
func (s *scanner) next() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	titles := s.waiting
	s.waiting = nil
	s.scanning = len(titles) > 0
	return titles
}

func (s *scanner) scan(ctx context.Context, titles []string) {
	scanCtx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()

	// An interrupted scan is not worth a warning, as the user asked for it.
	if err := s.service.Scan(scanCtx, s.library); err != nil && ctx.Err() == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.failures = append(s.failures, fmt.Errorf("could not ask Plex to scan %s: %w", strings.Join(titles, ", "), err))
	}
}

// wait returns the scans that failed, once all requests are answered. Exiting before that could prevent the last one
// from being sent. It must be called after the last upload.
func (s *scanner) wait() []error {
	s.requests.Wait()
	return s.failures
}

package upload

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/service/plex"
)

// newTestScanner returns a scanner for files of given titles, with the number of scans that Plex was asked for.
func newTestScanner(t *testing.T, scanStatus int, titles ...string) (*scanner, *atomic.Int32) {
	t.Helper()

	scans := &atomic.Int32{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /library/sections", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"2","title":"TV Shows"}]}}`)
	})
	mux.HandleFunc("GET /library/sections/2/refresh", func(w http.ResponseWriter, _ *http.Request) {
		scans.Add(1)
		w.WriteHeader(scanStatus)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	uploads := make([]*upload, len(titles))
	for i, title := range titles {
		uploads[i] = &upload{Title: title}
	}
	return newScanner(plex.NewService(server.URL, "token"), plex.LibraryKindTVShows, uploads), scans
}

func Test_Scanner_Scans_Once_Per_Complete_Title(t *testing.T) {
	scanner, scans := newTestScanner(t, http.StatusOK, "Several", "Several", "Several", "Single", "Failed")

	steps := []struct {
		title     string
		succeeded bool
		wantScans int32
		reason    string
	}{
		{"Several", true, 0, "two files are left"},
		{"Several", true, 0, "one file is left"},
		{"Several", false, 1, "the last file failed, but the others were uploaded"},
		{"Single", true, 2, "its only file was uploaded"},
		{"Failed", false, 2, "nothing was uploaded"},
	}
	for _, step := range steps {
		scanner.uploadDone(t.Context(), step.title, step.succeeded)
		assert.Empty(t, scanner.wait())
		assert.Equal(t, step.wantScans, scans.Load(), "%s: %s", step.title, step.reason)
	}
}

func Test_Scanner_Shares_Next_Request_While_Plex_Answers(t *testing.T) {
	requests := make(chan struct{}, 4)
	answer := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /library/sections", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Movies"}]}}`)
	})
	mux.HandleFunc("GET /library/sections/1/refresh", func(_ http.ResponseWriter, _ *http.Request) {
		requests <- struct{}{}
		<-answer
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	scanner := newScanner(plex.NewService(server.URL, "token"), plex.LibraryKindMovies, []*upload{
		{Title: "A"}, {Title: "B"}, {Title: "C"}, {Title: "D"},
	})

	scanner.uploadDone(t.Context(), "A", true)
	<-requests
	// Plex only answers after these calls, so they would time out if they waited for it.
	for _, title := range []string{"B", "C", "D"} {
		scanner.uploadDone(t.Context(), title, true)
	}
	close(answer)

	assert.Empty(t, scanner.wait())
	assert.Len(t, requests, 1, "B, C and D share one request")
}

func Test_Scanner_Keeps_Failures(t *testing.T) {
	scanner, _ := newTestScanner(t, http.StatusInternalServerError, "Show")

	scanner.uploadDone(t.Context(), "Show", true)

	failures := scanner.wait()
	require.Len(t, failures, 1)
	assert.ErrorContains(t, failures[0], "Show")
	assert.ErrorContains(t, failures[0], "500")
}

func Test_Scanner_Ignores_Interruption(t *testing.T) {
	scanner, scans := newTestScanner(t, http.StatusOK, "Show", "Show")
	ctx, cancel := context.WithCancel(t.Context())

	scanner.uploadDone(ctx, "Show", true)
	cancel()
	scanner.uploadDone(ctx, "Show", false)

	assert.Empty(t, scanner.wait())
	assert.Zero(t, scans.Load())
}

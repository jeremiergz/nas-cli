package plex

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Libraries_Returns_Only_Listed_Sections(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Movies"},{"key":"2","title":"TV Shows"}]}}`)
	}))
	defer server.Close()

	service := NewService(server.URL, "token")
	libraries, err := service.Libraries(t.Context())
	assert.NoError(t, err)
	assert.Equal(t, []Library{{ID: 1, Name: "Movies"}, {ID: 2, Name: "TV Shows"}}, libraries)

	_, err = service.Libraries(t.Context())
	assert.NoError(t, err)
	assert.Equal(t, int32(1), requests.Load(), "libraries should be cached per service")
}

func Test_LibraryID_Finds_Library_By_Kind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Movies"},{"key":"2","title":"TV Shows"}]}}`)
	}))
	defer server.Close()
	service := NewService(server.URL, "token")

	id, err := service.LibraryID(t.Context(), LibraryKindTVShows)
	assert.NoError(t, err)
	assert.Equal(t, 2, id)

	_, err = service.LibraryID(t.Context(), LibraryKindAnimes)
	assert.ErrorContains(t, err, "animes")
}

func Test_Scan_Refreshes_Library_Of_Kind(t *testing.T) {
	var scanned []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /library/sections", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Movies"},{"key":"2","title":"TV Shows"}]}}`)
	})
	// Plex answers with an empty body.
	mux.HandleFunc("GET /library/sections/{id}/refresh", func(_ http.ResponseWriter, r *http.Request) {
		scanned = append(scanned, r.PathValue("id"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	service := NewService(server.URL, "token")

	assert.NoError(t, service.Scan(t.Context(), LibraryKindTVShows))
	assert.ErrorContains(t, service.Scan(t.Context(), LibraryKindAnimes), "animes")
	assert.Equal(t, []string{"2"}, scanned)
}

func Test_Get_Reports_HTTP_Errors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "<html>Unauthorized</html>", http.StatusUnauthorized)
	}))
	defer server.Close()

	err := NewService(server.URL, "token").Get(t.Context(), "/library/sections", new(struct{}))
	assert.ErrorContains(t, err, "401 Unauthorized")
}

func Test_Get_Stops_When_Context_Is_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := NewService("http://localhost", "token").Get(ctx, "/", new(struct{}))
	assert.ErrorIs(t, err, context.Canceled)
}

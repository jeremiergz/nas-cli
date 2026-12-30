package plex

import (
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
		fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Movies"},{"key":"2","title":"TV Shows"}]}}`)
	}))
	defer server.Close()

	service := NewService(server.URL, "token")
	libraries, err := service.Libraries()
	assert.NoError(t, err)
	assert.Equal(t, []Library{{ID: 1, Name: "Movies"}, {ID: 2, Name: "TV Shows"}}, libraries)

	_, err = service.Libraries()
	assert.NoError(t, err)
	assert.Equal(t, int32(1), requests.Load(), "libraries should be cached per service")
}

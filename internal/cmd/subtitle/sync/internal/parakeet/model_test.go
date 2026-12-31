package parakeet

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/config"
)

func serveModel(t *testing.T, status int, content string) Model {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256([]byte("model"))
	return Model{URL: server.URL, SHA256: hex.EncodeToString(sum[:]), Size: 5}
}

func Test_Download_Saves_Model(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", "model.bin")
	var received int64

	err := serveModel(t, http.StatusOK, "model").Download(t.Context(), path, func(r int64) { received = r })

	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "model", string(content))
	assert.EqualValues(t, 5, received)
}

func Test_Download_Leaves_No_File_When_It_Fails(t *testing.T) {
	tests := map[string]struct {
		status  int
		content string
		want    string
	}{
		"corrupted": {status: http.StatusOK, content: "mod", want: "checksum"},
		"not found": {status: http.StatusNotFound, want: "404"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()

			err := serveModel(t, tt.status, tt.content).Download(t.Context(), filepath.Join(dir, "model.bin"), func(int64) {})

			assert.ErrorContains(t, err, tt.want)
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, files)
		})
	}
}

func Test_ModelPath_Uses_Configuration(t *testing.T) {
	t.Cleanup(viper.Reset)
	path := filepath.Join(t.TempDir(), "model.bin")
	viper.Set(config.KeyParakeetModel, path)

	_, _, err := ModelPath()
	assert.ErrorIs(t, err, os.ErrNotExist, "a configured model is never downloaded")

	require.NoError(t, os.WriteFile(path, nil, 0o600))
	got, exists, err := ModelPath()
	require.NoError(t, err)
	assert.True(t, exists)
	assert.Equal(t, path, got)
}

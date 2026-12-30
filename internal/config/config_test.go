package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Save_Writes_Configuration_Readable_By_Owner_Only(t *testing.T) {
	previousDir := Dir
	Dir = t.TempDir()
	t.Cleanup(func() { Dir = previousDir })

	path := filepath.Join(Dir, Filename)
	require.NoError(t, os.WriteFile(path, []byte("old: true\n"), 0o644))

	require.NoError(t, Save())

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, SecretFileMode, info.Mode().Perm())

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(content), "tmdb:")
	assert.NotContains(t, string(content), "old: true")
}

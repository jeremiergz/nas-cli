package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/viper"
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

// Keys are declared as constants, in OrderedKeys and in the Config structure: a key missing
// from any of them would be impossible to set, or lost when the configuration is saved.
func Test_Save_Keeps_All_Keys(t *testing.T) {
	previousDir := Dir
	Dir = t.TempDir()
	viper.Reset()
	t.Cleanup(func() {
		Dir = previousDir
		viper.Reset()
	})

	for i, key := range OrderedKeys {
		viper.Set(key, i+1)
	}
	require.NoError(t, Save())

	saved := viper.New()
	saved.SetConfigFile(filepath.Join(Dir, Filename))
	saved.SetConfigType("yaml")
	require.NoError(t, saved.ReadInConfig())

	assert.Equal(t, slices.Sorted(slices.Values(OrderedKeys)), slices.Sorted(slices.Values(saved.AllKeys())))
	for i, key := range OrderedKeys {
		assert.NotEmpty(t, saved.Get(key), key)
		if value, ok := saved.Get(key).(int); ok {
			assert.Equal(t, i+1, value, key)
		}
	}
}

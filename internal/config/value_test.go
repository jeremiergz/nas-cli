package config

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Set_Parses_Values(t *testing.T) {
	t.Cleanup(viper.Reset)
	tests := []struct {
		key    string
		values []string
		want   any
	}{
		{KeySSHPort, []string{"2222"}, 2222},
		{KeySCPChownUID, []string{"0"}, 0},
		{KeyTermRefreshInterval, []string{"500ms"}, 500 * time.Millisecond},
		{KeyPlexAPIURL, []string{"https://plex.local:32400"}, "https://plex.local:32400"},
		{KeySCPDestMoviesPaths, []string{"/mnt/tank/My Movies", "/mnt/b"}, []string{"/mnt/tank/My Movies", "/mnt/b"}},
		{KeySCPDestMoviesPaths, []string{""}, []string{}},
	}
	for _, tt := range tests {
		require.NoError(t, Set(tt.key, tt.values...))
		assert.Equal(t, tt.want, viper.Get(tt.key))
	}
}

func Test_Set_Rejects_Invalid_Values(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	for key, value := range map[string]string{
		KeySSHPort:             "abc",
		KeySCPChownGID:         "media",
		KeySCPChownUID:         "-1",
		KeyTermRefreshInterval: "1",
		KeyPlexAPIURL:          "localhost:32400",
	} {
		assert.ErrorContains(t, Set(key, value), key)
		assert.False(t, viper.IsSet(key))
	}
	assert.Error(t, Set(KeySSHPort, "70000"))
}

func Test_Display(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set(KeyTermRefreshInterval, time.Second)
	viper.Set(KeySSHPort, 22)
	viper.Set(KeySCPDestMoviesPaths, []string{"/mnt/My Movies", "/mnt/b"})

	assert.Equal(t, "1s", Display(KeyTermRefreshInterval))
	assert.Equal(t, "22", Display(KeySSHPort))
	assert.Equal(t, "/mnt/My Movies, /mnt/b", Display(KeySCPDestMoviesPaths))
}

func Test_Secrets_Are_Hidden(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set(KeyPlexAPIURL, "https://localhost")
	viper.Set(KeyPlexAPIToken, "secret")
	viper.Set(KeyTMDBAPIKey, "")

	assert.Equal(t, mask, Display(KeyPlexAPIToken))
	assert.Empty(t, Display(KeyTMDBAPIKey))

	settings, err := json.Marshal(Settings())
	require.NoError(t, err)
	assert.JSONEq(t, `{"plex": {"api": {"token": "********", "url": "https://localhost"}}, "tmdb": {"api": {"key": ""}}}`, string(settings))
	assert.Equal(t, "secret", viper.GetString(KeyPlexAPIToken))
}

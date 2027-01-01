package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

var (
	listKeys   = []string{KeySCPDestAnimesPaths, KeySCPDestMoviesPaths, KeySCPDestTVShowsPaths}
	secretKeys = []string{KeyPlexAPIToken, KeyTMDBAPIKey}
)

// Shown in place of secrets.
const mask = "********"

// IsList reports whether the entry holds several values.
func IsList(key string) bool {
	return slices.Contains(listKeys, key)
}

// Set changes an entry without saving it. Only lists take several values, and an empty value empties them.
func Set(key string, values ...string) error {
	value, err := parse(key, values)
	if err != nil {
		return fmt.Errorf("invalid value for %s: %w", key, err)
	}
	viper.Set(key, value)
	return nil
}

func parse(key string, values []string) (any, error) {
	if IsList(key) {
		return slices.DeleteFunc(slices.Clone(values), func(value string) bool { return value == "" }), nil
	}

	value := values[0]
	switch key {
	case KeySCPChownGID, KeySCPChownUID:
		if id, err := strconv.Atoi(value); err == nil && id >= 0 {
			return id, nil
		}
		return nil, fmt.Errorf("%q is not an ID", value)

	case KeySSHPort:
		if port, err := strconv.Atoi(value); err == nil && port >= 1 && port <= 65535 {
			return port, nil
		}
		return nil, fmt.Errorf("%q is not a port between 1 and 65535", value)

	case KeyTermRefreshInterval:
		if interval, err := time.ParseDuration(value); err == nil && interval > 0 {
			return interval, nil
		}
		return nil, fmt.Errorf("%q is not a duration such as 500ms or 1s", value)

	case KeyPlexAPIURL:
		if address, err := url.Parse(value); err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") {
			return nil, errors.New("expected an address such as https://localhost:32400")
		}
	}
	return value, nil
}

// Values returns the values of an entry. Only lists have any number of them.
func Values(key string) []string {
	if IsList(key) {
		return viper.GetStringSlice(key)
	}
	return []string{fmt.Sprint(viper.Get(key))}
}

// Display returns the value of an entry on a single line, without its content if it is a secret.
func Display(key string) string {
	value := strings.Join(Values(key), ", ")
	if value != "" && slices.Contains(secretKeys, key) {
		return mask
	}
	return value
}

// Settings returns all entries as nested maps, without the content of secrets.
func Settings() map[string]any {
	settings := viper.AllSettings()
	maskSecrets(settings, "")
	return settings
}

func maskSecrets(settings map[string]any, prefix string) {
	for name, value := range settings {
		key := prefix + name
		if nested, ok := value.(map[string]any); ok {
			maskSecrets(nested, key+".")
		} else if value != "" && slices.Contains(secretKeys, key) {
			settings[name] = mask
		}
	}
}

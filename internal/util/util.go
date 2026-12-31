package util

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// SortAlphabetically sorts given list, ignoring case.
func SortAlphabetically(list []string) {
	lowercased := make(map[string]string, len(list))
	for _, item := range list {
		lowercased[item] = strings.ToLower(item)
	}
	slices.SortFunc(list, func(a, b string) int {
		return strings.Compare(lowercased[a], lowercased[b])
	})
}

// Removes all diacritics from given string.
func RemoveDiacritics(s string) string {
	diacriticsTransformer := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	output, _, err := transform.String(diacriticsTransformer, s)
	if err != nil {
		return s
	}

	return output
}

// Returns an error from a list of strings.
//
// Useful when using stdout & stderr buffers from a command output.
func ErrorFromStrings(err error, messages ...string) error {
	errs := []error{err}
	for _, message := range messages {
		// Commands end their output with a line break, which would add a blank line after the error.
		message = strings.TrimRight(message, "\r\n")
		if message != "" {
			errs = append(errs, errors.New(message))
		}
	}
	return errors.Join(errs...)
}

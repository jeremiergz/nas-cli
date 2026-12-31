package aligner

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jeremiergz/nas-cli/internal/util"
)

// ISO 639-2 codes of the supported languages.
const (
	English = "eng"
	French  = "fre"
)

const (
	// Shorter words are too common, and too often misheard.
	minWordLength = 4

	// Words are compared by their first letters, to ignore plurals and conjugations.
	stemLength = 5
)

var ligatures = strings.NewReplacer("œ", "oe", "æ", "ae")

// normalize returns a text in lowercase, without diacritics or ligatures.
func normalize(text string) string {
	return util.RemoveDiacritics(ligatures.Replace(strings.ToLower(text)))
}

// splitWords returns the normalized words of a text.
func splitWords(text string) []string {
	return strings.FieldsFunc(normalize(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// stem returns an empty string for words that are too short.
func stem(word string) string {
	length := utf8.RuneCountInString(word)
	if length < minWordLength {
		return ""
	}
	if length <= stemLength {
		return word
	}
	return string([]rune(word)[:stemLength])
}

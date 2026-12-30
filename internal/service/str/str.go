package str

import (
	"unicode/utf8"

	"github.com/jeremiergz/nas-cli/internal/util"
)

// Padder computes the padding needed to align names of different lengths in a column.
type Padder struct {
	maxFilenameLength int
}

// NewPadder returns a Padder aligned on the longest of the given names.
func NewPadder(filenames []string) *Padder {
	maxFilenameLength := 0
	for _, filename := range filenames {
		maxFilenameLength = max(maxFilenameLength, displayLength(filename))
	}

	return &Padder{maxFilenameLength: maxFilenameLength}
}

// PaddingLength returns how many spaces the given name needs to reach the aligned column, plus margin.
func (p *Padder) PaddingLength(filename string, margin int) int {
	return p.maxFilenameLength - displayLength(filename) + margin
}

// displayLength counts characters after removing diacritics, so accented letters take one column.
func displayLength(s string) int {
	return utf8.RuneCountInString(util.RemoveDiacritics(s))
}

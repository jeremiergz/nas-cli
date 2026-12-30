package str

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_PaddingLength_Aligns_On_Longest_Name_Without_Diacritics(t *testing.T) {
	padder := NewPadder([]string{"Éléphant.mkv", "abc.mkv"})

	assert.Equal(t, 0, padder.PaddingLength("Éléphant.mkv", 0))
	assert.Equal(t, 5, padder.PaddingLength("abc.mkv", 0))
	assert.Equal(t, 6, padder.PaddingLength("abc.mkv", 1))
}

func Test_PaddingLength_Is_Zero_Without_Names(t *testing.T) {
	assert.Equal(t, 1, NewPadder(nil).PaddingLength("", 1))
}

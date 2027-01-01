package ui

import (
	"os"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
)

// Texts are compared without their colors.
func TestMain(m *testing.M) {
	pterm.DisableColor()
	os.Exit(m.Run())
}

func Test_Count(t *testing.T) {
	assert.Equal(t, "0 movies", Count(0, "movie"))
	assert.Equal(t, "1 movie", Count(1, "movie"))
	assert.Equal(t, "2 movies", Count(2, "movie"))
}

func Test_Title(t *testing.T) {
	assert.Equal(t, "\uf008  Movie", IconMovie.Title("Movie"))
	assert.Equal(t, "\uf008  Movie  1 GB · mkv", IconMovie.Title("Movie", "1 GB", "mkv"))
}

func Test_Pad_Counts_Displayed_Columns(t *testing.T) {
	pterm.EnableColor()
	t.Cleanup(pterm.DisableColor)

	assert.Equal(t, pterm.Red("ab")+"  ", Pad(pterm.Red("ab"), 4))
	assert.Equal(t, "🇫🇷  ", Pad("🇫🇷", 4))
	assert.Equal(t, "abcde", Pad("abcde", 4))
	assert.Equal(t, 4, MaxWidth([]string{"abc", pterm.Red("abcd"), "🇫🇷"}))
}

func Test_Flag_Always_Takes_Two_Columns(t *testing.T) {
	for language, want := range map[string]string{"fre": "🇫🇷", "eng": "🇺🇸", "xyz": "XY", "": "  "} {
		assert.Equal(t, want, Flag(language), language)
		assert.Equal(t, 2, Width(Flag(language)), language)
	}
}

func Test_File(t *testing.T) {
	tests := map[string]string{
		"Movie.mkv":            "\uf1c8  Movie.mkv",
		"Poster.JPG":           "\uf03e  Poster.JPG",
		"notes.txt":            "\uf15b  notes.txt",
		"Movie.fre.srt":        "\uf15c  🇫🇷 Movie.fre.srt",
		"Movie.fre.forced.srt": "\uf15c  🇫🇷 Movie.fre.forced.srt  forced",
		"Movie.srt":            "\uf15c     Movie.srt",
		"Some.Movie.2020.srt":  "\uf15c     Some.Movie.2020.srt",
	}
	for name, want := range tests {
		assert.Equal(t, want, File(name))
	}
}

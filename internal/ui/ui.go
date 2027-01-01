// Package ui defines how things are presented, for all commands to look the same.
//
// Colors must come from pterm, as this is what --no-color disables.
package ui

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/list"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/pterm/pterm"
	"golang.org/x/term"

	"github.com/jeremiergz/nas-cli/internal/util"
)

// Bold returns a highlighted text.
func Bold(s string) string {
	return pterm.Bold.Sprint(s)
}

// Details returns secondary information.
func Details(details ...string) string {
	return pterm.Gray(strings.Join(details, " · "))
}

// Origin returns what a file is made from, to show after its name.
func Origin(s string) string {
	return pterm.Gray("  ←  " + s)
}

// Destination returns where a file goes, to show after its name.
func Destination(s string) string {
	return pterm.Gray("  →  " + s)
}

// Count returns a number of things, whose name must be given in the singular.
func Count(count int, name string) string {
	if count != 1 {
		name += "s"
	}
	return fmt.Sprintf("%d %s", count, name)
}

// Pad adds spaces after a text, up to the given number of columns.
func Pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-Width(s)))
}

// Width returns how many columns a text takes in a terminal, without its colors.
func Width(s string) int {
	return text.StringWidthWithoutEscSequences(s)
}

// MaxWidth returns how many columns the longest text takes.
func MaxWidth(texts []string) int {
	width := 0
	for _, t := range texts {
		width = max(width, Width(t))
	}
	return width
}

// Flag returns the flag of a language, or the start of its code if it has none. It always takes two columns.
func Flag(language string) string {
	return Pad(cmp.Or(util.ToLanguageFlag(language), text.Trim(strings.ToUpper(language), 2)), 2)
}

// File returns a filename preceded by the icon of its type, and by a flag for subtitles.
func File(name string) string {
	extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch {
	case extension == util.AcceptedSubtitleExtension:
		return SubtitleFile(name)
	case slices.Contains(util.AcceptedVideoExtensions, extension):
		return IconVideo.Label(name)
	case slices.Contains(util.AcceptedImageExtensions, extension):
		return IconImage.Label(name)
	default:
		return IconFile.Label(name)
	}
}

// SubtitleFile returns the name of a subtitle file, whose language is read from "<name>.<language>[.forced].<extension>".
func SubtitleFile(name string) string {
	stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	stem, isForced := strings.CutSuffix(stem, ".forced")

	language := strings.TrimPrefix(filepath.Ext(stem), ".")
	if len(language) != 3 {
		// This is part of the name.
		language = ""
	}

	label := IconSubtitleFile.Label(Flag(language) + " " + name)
	if isForced {
		label += "  " + Details("forced")
	}
	return label
}

// MediaType returns the icon and the name of a type of media, given the name of its command.
func MediaType(mediaType string) (Icon, string) {
	switch mediaType {
	case "animes":
		return IconAnime, "Animes"
	case "movies":
		return IconMovie, "Movies"
	case "shows":
		return IconShow, "Shows"
	case "tvshows":
		return IconShow, "TV shows"
	default:
		return IconFile, mediaType
	}
}

// NewTree returns a list whose items are connected by lines.
func NewTree() list.Writer {
	style := list.StyleConnectedLight
	for _, connector := range []*string{
		&style.CharItemSingle,
		&style.CharItemTop,
		&style.CharItemFirst,
		&style.CharItemMiddle,
		&style.CharItemVertical,
		&style.CharItemBottom,
	} {
		*connector = pterm.Gray(*connector)
	}
	tree := list.NewWriter()
	tree.SetStyle(style)
	return tree
}

// PrintSuccess prints a message to the default output of pterm, as the next ones do.
func PrintSuccess(format string, args ...any) {
	pterm.Println(IconSuccess.Label(fmt.Sprintf(format, args...)))
}

// PrintInfo prints a message about something that may be unexpected.
func PrintInfo(format string, args ...any) {
	pterm.Println(IconInfo.Label(fmt.Sprintf(format, args...)))
}

// PrintWarning prints a message about something that was not done.
func PrintWarning(format string, args ...any) {
	pterm.Println(IconWarning.Label(fmt.Sprintf(format, args...)))
}

// IsTerminal tells whether someone reads the output, rather than another program.
func IsTerminal(out io.Writer) bool {
	file, ok := out.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

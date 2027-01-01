package list

import (
	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/ui"
)

// state tells which images are present next to the videos of a movie or a show: "poster.jpg" and "background.jpg",
// as well as one "Season<number>.jpg" per season for shows.
type state int

const (
	stateUnknown    state = iota // There is no video.
	stateComplete                // All images are present.
	stateIncomplete              // No image is present.
	statePartial                 // Some images are missing.
)

// label returns the name of a movie or a show followed by its state, which is aligned after the longest name.
func (s state) label(name string, nameWidth int) string {
	paddedName := ui.Pad(name, nameWidth) + "  "
	switch s {
	case stateComplete:
		return ui.IconSuccess.Label(paddedName + pterm.Green("complete"))
	case stateIncomplete:
		return ui.IconError.Label(paddedName + pterm.Red("incomplete"))
	case statePartial:
		return ui.IconPartial.Label(paddedName + pterm.Yellow("partial"))
	default:
		// Takes the place of the icon.
		return "   " + name
	}
}

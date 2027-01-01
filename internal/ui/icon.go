package ui

import (
	"github.com/pterm/pterm"
)

// Icon is shown in front of a text to tell what it is about.
//
// All icons have the same width, but are only displayed by terminals using a Nerd Font.
type Icon struct {
	glyph string
	color pterm.Color
}

// Icons of results and messages.
var (
	IconError    = Icon{"\uf057", pterm.FgRed}    // nf-fa-times_circle
	IconInfo     = Icon{"\uf05a", pterm.FgBlue}   // nf-fa-info_circle
	IconPartial  = Icon{"\uf042", pterm.FgYellow} // nf-fa-circle_half_stroke
	IconQuestion = Icon{"\uf059", pterm.FgBlue}   // nf-fa-question_circle
	IconSuccess  = Icon{"\uf058", pterm.FgGreen}  // nf-fa-check_circle
	IconWarning  = Icon{"\uf06a", pterm.FgYellow} // nf-fa-exclamation_circle
)

// Icons of media.
var (
	IconAnime        = Icon{"\uf005", pterm.FgMagenta} // nf-fa-star
	IconAudio        = Icon{"\uf028", pterm.FgCyan}    // nf-fa-volume_up
	IconImage        = Icon{"\uf03e", pterm.FgCyan}    // nf-fa-picture_o
	IconLibrary      = Icon{"\uf1c0", pterm.FgBlue}    // nf-fa-database
	IconMovie        = Icon{"\uf008", pterm.FgMagenta} // nf-fa-film
	IconShow         = Icon{"\uf26c", pterm.FgMagenta} // nf-fa-tv
	IconSubtitle     = Icon{"\uf20a", pterm.FgYellow}  // nf-fa-closed_captioning
	IconSubtitleFile = Icon{"\uf15c", pterm.FgBlue}    // nf-fa-file_text
	IconVideo        = Icon{"\uf1c8", pterm.FgMagenta} // nf-fa-file_video_o
)

// Other icons.
var (
	IconCalendar = Icon{"\uf073", pterm.FgRed}     // nf-fa-calendar_days
	IconChip     = Icon{"\uf2db", pterm.FgCyan}    // nf-fa-microchip
	IconClock    = Icon{"\uf017", pterm.FgGray}    // nf-fa-clock_o
	IconCommit   = Icon{"\uf126", pterm.FgMagenta} // nf-fa-code_fork
	IconComputer = Icon{"\uf109", pterm.FgBlue}    // nf-fa-laptop
	IconFile     = Icon{"\uf15b", pterm.FgGray}    // nf-fa-file
	IconFolder   = Icon{"\uf07b", pterm.FgBlue}    // nf-fa-folder
	IconLink     = Icon{"\uf0c1", pterm.FgCyan}    // nf-fa-link
	IconTag      = Icon{"\uf02b", pterm.FgGreen}   // nf-fa-tag
)

// String returns the icon in its color.
func (i Icon) String() string {
	return i.color.Sprint(i.glyph)
}

// Label returns a text preceded by the icon.
func (i Icon) Label(text string) string {
	// Icons are wider than a character, and would touch the text with a single space.
	return i.String() + "  " + text
}

// Title returns a highlighted text preceded by the icon, and followed by details if there are any.
func (i Icon) Title(text string, details ...string) string {
	title := i.Label(Bold(text))
	if len(details) > 0 {
		title += "  " + Details(details...)
	}
	return title
}

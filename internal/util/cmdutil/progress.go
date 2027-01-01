package cmdutil

import (
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/ui"
)

// These separate the parts of a progress line, and are removed before printing.
const (
	// Between the message, the status and the elapsed time.
	partSeparator = "\x1f"
	// Before each detail added to the message.
	detailSeparator = "\x1e"
	// Before the detail that is only shown while the task is running.
	liveSeparator = "\x1d"
)

const (
	// Enough for "100%" and a space.
	statusWidth = 5
	// Enough for most elapsed times, to align what follows.
	elapsedWidth = 5
)

// formatProgress makes a progress writer print the status first, and fit its lines to the given width. On its own,
// the library prints the status last, and cuts the end of long lines.
func formatProgress(pw progress.Writer, out io.Writer, width func() int) {
	// It does not see that this is a terminal, so it leaves lines whole.
	pw.SetOutputWriter(&lineWriter{out: out, width: width})
	options := &pw.Style().Options
	options.Separator = partSeparator
	options.PercentFormat = "%.0f%%" + partSeparator
	options.PercentIndeterminate = partSeparator
	options.DoneString = ui.IconSuccess.String() + partSeparator
	options.ErrorString = ui.IconError.String() + partSeparator
}

type lineWriter struct {
	out io.Writer
	// Called for each write, as the terminal can be resized.
	width func() int
}

// Write expects whole lines, which is how the library renders them.
func (w *lineWriter) Write(p []byte) (int, error) {
	width := w.width()
	lines := strings.Split(string(p), "\n")
	for i, line := range lines {
		lines[i] = formatLine(line, width)
	}
	if _, err := io.WriteString(w.out, strings.Join(lines, "\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}

// formatLine wraps the lines of finished tasks, which are printed once. Those of other tasks are redrawn in place, and
// the library expects each of them to take a single row: their name is shortened instead.
func formatLine(line string, width int) string {
	// The first line also erases the previous ones.
	eraseLine := text.EraseLine.Sprint()
	erasing := ""
	if before, after, ok := strings.CutLast(line, eraseLine); ok {
		// Lines are erased from the cursor, which is not at their start when the terminal shows ^C.
		erasing, line = "\r"+before+eraseLine, after
	}

	parts := strings.Split(line, partSeparator)
	if len(parts) != 3 {
		return erasing + line
	}
	message, status, elapsed := parts[0], parts[1], strings.Trim(parts[2], " []")
	if strings.HasSuffix(status, "%") || status == "" {
		name, _, _ := strings.Cut(message, detailSeparator)
		name, live, _ := strings.Cut(name, liveSeparator)
		if live != "" {
			elapsed = ui.Pad(elapsed, elapsedWidth) + "  " + live
		}
		return erasing + formatRunning(name, status, elapsed, width)
	}
	return erasing + formatFinished(message, status, elapsed, width)
}

func formatRunning(name, status, elapsed string, width int) string {
	nameWidth := width - statusWidth - ui.Width("  "+elapsed)
	if ui.Width(name) > nameWidth {
		name = shortenName(name, nameWidth)
	}
	line := ui.Pad(pterm.Blue(status), statusWidth) + name + "  " + pterm.Gray(elapsed)
	// Trim allocates the whole width, which is unlimited outside of a terminal.
	if ui.Width(line) > width {
		line = text.Trim(line, width)
	}
	return line
}

// formatFinished aligns all rows with the name, and moves details to the next row as a whole.
func formatFinished(message, status, elapsed string, width int) string {
	indentWidth := min(statusWidth, width/2)
	rowWidth := width - indentWidth

	parts := strings.Split(message, detailSeparator)
	name, _, _ := strings.Cut(parts[0], liveSeparator)
	details := parts[1:]
	row := name + "  " + pterm.Gray(elapsed)
	if ui.Width(row) > rowWidth {
		row = strings.TrimRight(name, " ") + "  " + pterm.Gray(elapsed)
	}

	var rows []string
	separator := ui.Pad("", elapsedWidth-ui.Width(elapsed)) + "  "
	for _, detail := range details {
		if joined := row + separator + detail; ui.Width(joined) <= rowWidth {
			row = joined
		} else {
			rows = append(rows, wrapRow(row, rowWidth)...)
			row = detail
		}
		separator = "  "
	}
	rows = append(rows, wrapRow(row, rowWidth)...)

	return ui.Pad(status, indentWidth) + strings.Join(rows, "\n"+strings.Repeat(" ", indentWidth))
}

// wrapRow leaves rows that fit as is, since wrapping drops the spaces used for alignment.
func wrapRow(row string, width int) []string {
	if ui.Width(row) <= width {
		return []string{row}
	}
	rows := strings.Split(text.WrapSoft(row, max(1, width)), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

// shortenName removes the middle of a name, and pads it to keep elapsed times aligned. More of the end is kept than of
// the start, as it tells episodes and languages apart.
func shortenName(name string, width int) string {
	name = strings.TrimRight(text.StripEscape(name), " ")
	if nameWidth := ui.Width(name); nameWidth > width {
		// Without the ellipsis.
		available := width - 1
		end := name[len(text.Trim(name, nameWidth-available*2/3)):]
		start := text.Trim(name, available-ui.Width(end))
		name = start + "…" + end
	}
	return ui.Pad(name, width)
}

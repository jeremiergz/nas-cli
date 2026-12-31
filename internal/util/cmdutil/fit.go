package cmdutil

import (
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/jedib0t/go-pretty/v6/text"
)

const (
	// Ends the message of a progress line, before its status. It is removed before printing.
	statusSeparator = "\x1f"

	// Precedes the following rows of a wrapped line.
	wrapIndent = "  "
)

// fitProgress makes the lines of a progress writer fit the terminal. On its own, the library cuts the end of those that
// are too long, including their status. It does not see that fittedWriter is a terminal, so it leaves them whole.
func fitProgress(pw progress.Writer, out io.Writer, width func() int) {
	pw.SetOutputWriter(&fittedWriter{out: out, width: width})
	pw.Style().Options.Separator = statusSeparator
}

type fittedWriter struct {
	out io.Writer
	// Called for each write, as the terminal can be resized.
	width func() int
}

// Write expects whole lines, which is how the library renders them.
func (w *fittedWriter) Write(p []byte) (int, error) {
	width := w.width()
	lines := strings.Split(string(p), "\n")
	for i, line := range lines {
		lines[i] = fitLine(line, width)
	}
	if _, err := io.WriteString(w.out, strings.Join(lines, "\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}

// fitLine wraps the lines of finished tasks, which are printed once. Those of other tasks are redrawn in place, and
// the library expects each of them to take a single row: their message is shortened instead.
func fitLine(line string, width int) string {
	// The first line also erases the previous ones.
	eraseLine := text.EraseLine.Sprint()
	erasing := ""
	if before, after, ok := strings.CutLast(line, eraseLine); ok {
		erasing, line = before+eraseLine, after
	}

	message, status, _ := strings.Cut(line, statusSeparator)
	line = message + status
	if text.StringWidthWithoutEscSequences(line) > width {
		if strings.Contains(status, SymbolSuccess) || strings.Contains(status, SymbolError) {
			line = wrapLine(line, width)
		} else {
			messageWidth := width - text.StringWidthWithoutEscSequences(status)
			line = text.Trim(shortenMessage(message, messageWidth)+status, width)
		}
	}
	return erasing + line
}

func wrapLine(line string, width int) string {
	rows := strings.Split(text.WrapSoft(line, max(1, width-len(wrapIndent))), "\n")
	for i, row := range rows {
		rows[i] = strings.TrimRight(row, " ")
	}
	return strings.Join(rows, "\n"+wrapIndent)
}

// shortenMessage removes the middle of a message, and pads it to keep statuses aligned. More of the end is kept than of
// the start, as it tells episodes and languages apart.
func shortenMessage(message string, width int) string {
	message = strings.TrimRight(text.StripEscape(message), " ")
	if messageWidth := text.StringWidthWithoutEscSequences(message); messageWidth >= width {
		// Without the ellipsis and the space before the status.
		available := width - 2
		end := message[len(text.Trim(message, messageWidth-available*2/3)):]
		start := text.Trim(message, available-text.StringWidthWithoutEscSequences(end))
		message = start + "…" + end
	}
	return text.Pad(message, width, ' ')
}

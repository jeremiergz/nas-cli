package cmdutil

import (
	"strings"
	"testing"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
)

const testMessage = "The Extraordinary Adventures - S01E02.eng.srt "

// renderFitted returns what the library really prints for a tracker, after updating it.
func renderFitted(t *testing.T, width int, update func(tracker *progress.Tracker)) string {
	t.Helper()

	out := &SyncBuffer{}
	pw := newProgressWriter(out, 1)
	fitProgress(pw, out, func() int { return width })
	tracker := &progress.Tracker{Message: testMessage, Total: 100}
	// This starts the tracker, which must not be done yet.
	pw.AppendTracker(tracker)
	update(tracker)

	rendered := make(chan struct{})
	go func() {
		defer close(rendered)
		pw.Render()
	}()
	assert.Eventually(t, func() bool {
		pw.Stop()
		select {
		case <-rendered:
			return true
		default:
			return false
		}
	}, 5*time.Second, 5*time.Millisecond)

	// Each frame erases the previous one.
	frames := strings.Split(strings.TrimSuffix(out.String(), "\n"), text.EraseLine.Sprint())
	return frames[len(frames)-1]
}

func assertFits(t *testing.T, rendered string, width int) {
	t.Helper()
	assert.NotContains(t, rendered, statusSeparator)
	for row := range strings.SplitSeq(rendered, "\n") {
		assert.LessOrEqual(t, text.StringWidthWithoutEscSequences(row), width, row)
	}
}

func Test_FitProgress_Keeps_Lines_That_Fit(t *testing.T) {
	rendered := renderFitted(t, 80, func(tracker *progress.Tracker) { tracker.SetValue(45) })

	assert.Equal(t, testMessage+" 45% [0s]", rendered)
}

func Test_FitProgress_Wraps_Finished_Tasks(t *testing.T) {
	for symbol, finish := range map[string]func(*progress.Tracker){
		SymbolSuccess: (*progress.Tracker).MarkAsDone,
		SymbolError:   (*progress.Tracker).MarkAsErrored,
	} {
		rendered := renderFitted(t, 40, func(tracker *progress.Tracker) {
			tracker.UpdateMessage(testMessage + pterm.Green("(278 matches)"))
			AddTrackerNotice(tracker, "timing changes at about 0:14:09 (-8.0s)")
			finish(tracker)
		})

		assertFits(t, rendered, 40)
		assert.Contains(t, rendered, "\n"+wrapIndent)
		assert.Equal(t,
			testMessage+"(278 matches) "+SymbolWarning+" timing changes at about 0:14:09 (-8.0s) "+symbol+" [0s]",
			strings.Join(strings.Fields(text.StripEscape(rendered)), " "),
		)
	}
}

func Test_FitProgress_Shortens_Running_Tasks(t *testing.T) {
	rendered := renderFitted(t, 40, func(tracker *progress.Tracker) { tracker.SetValue(45) })

	assert.Equal(t, "The Extrao…es - S01E02.eng.srt  45% [0s]", rendered)
}

func Test_FitLine_Keeps_Erasing_Previous_Lines(t *testing.T) {
	erasing := strings.Repeat(text.CursorUp.Sprint()+text.EraseLine.Sprint(), 2)

	for _, status := range []string{" 45% [1s]", "  " + SymbolSuccess + "  [1s]"} {
		line := testMessage + statusSeparator + status
		assert.Equal(t, erasing+fitLine(line, 30), fitLine(erasing+line, 30))
	}
	assert.Equal(t, erasing, fitLine(erasing, 30))
}

func Test_FitLine_Only_Reads_The_Status(t *testing.T) {
	line := "Movie " + SymbolSuccess + " 100% speed +4.3%.eng.srt " + statusSeparator + " 45% [1s]"

	fitted := fitLine(line, 25)

	assertFits(t, fitted, 25)
	assert.NotContains(t, fitted, "\n")
	assert.True(t, strings.HasSuffix(fitted, " 45% [1s]"), fitted)
}

func Test_FitLine_Fits_Any_Width(t *testing.T) {
	for _, message := range []string{testMessage, "映画の名前はとても長いです.mkv ", strings.Repeat("e\u0301", 40) + ".mkv "} {
		for width := 1; width < 60; width++ {
			running := fitLine(message+statusSeparator+" 45% [1m2s]", width)
			assertFits(t, running, width)
			assert.NotContains(t, running, "\n")
			assert.NotContains(t, running, "…\u0301", "accents must stay with their letter")

			// Indented rows need room for a wide character.
			if width >= len(wrapIndent)+2 {
				assertFits(t, fitLine(message+statusSeparator+"  "+SymbolSuccess+"  [1m2s]", width), width)
			}
		}
	}
}

func Test_ShortenMessage_Keeps_Statuses_Aligned(t *testing.T) {
	// Padded to the length of a longer name.
	assert.Equal(t, "movie.srt"+strings.Repeat(" ", 11), shortenMessage("movie.srt"+strings.Repeat(" ", 50), 20))
}

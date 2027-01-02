package cmdutil

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"

	"github.com/jeremiergz/nas-cli/internal/ui"
)

const testName = "The Extraordinary Adventures - S01E02.eng.srt "

// Icons without their color.
var (
	errorIcon   = text.StripEscape(ui.IconError.String())
	successIcon = text.StripEscape(ui.IconSuccess.String())
	warningIcon = text.StripEscape(ui.IconWarning.String())
)

// renderProgress returns what the library really prints for a tracker, after updating it.
func renderProgress(t *testing.T, width int, update func(tracker *progress.Tracker)) string {
	t.Helper()

	out := &SyncBuffer{}
	pw := newProgressWriter(out, 1)
	formatProgress(pw, out, func() int { return width })
	tracker := &progress.Tracker{Message: testName, Total: 100}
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
	return text.StripEscape(frames[len(frames)-1])
}

// testLine returns a line as rendered by the library.
func testLine(message, status, elapsed string) string {
	return message + partSeparator + status + partSeparator + " [" + elapsed + "]"
}

func assertFits(t *testing.T, rendered string, width int) {
	t.Helper()
	assert.NotContains(t, rendered, partSeparator)
	assert.NotContains(t, rendered, detailSeparator)
	for row := range strings.SplitSeq(rendered, "\n") {
		assert.LessOrEqual(t, ui.Width(row), width, row)
	}
}

func Test_Progress_Prints_The_Status_First(t *testing.T) {
	assert.Equal(t, "45%  "+testName+"  0s", renderProgress(t, 80, func(tracker *progress.Tracker) {
		tracker.SetValue(45)
	}))
	assert.Equal(t, successIcon+"    "+testName+"  0s", renderProgress(t, 80, (*progress.Tracker).MarkAsDone))
	assert.Equal(t, errorIcon+"    "+testName+"  0s", renderProgress(t, 80, (*progress.Tracker).MarkAsErrored))
}

func Test_Progress_Wraps_Finished_Tasks(t *testing.T) {
	for icon, finish := range map[string]func(*progress.Tracker){
		successIcon: (*progress.Tracker).MarkAsDone,
		errorIcon:   (*progress.Tracker).MarkAsErrored,
	} {
		rendered := renderProgress(t, 40, func(tracker *progress.Tracker) {
			AddTrackerDetail(tracker, pterm.Green("278 matches"))
			AddTrackerNotice(tracker, "timing changes at about 0:14:09 (-8.0s)")
			finish(tracker)
		})

		assertFits(t, rendered, 40)
		for row := range strings.SplitSeq(rendered, "\n") {
			assert.True(t, strings.HasPrefix(row, icon) || strings.HasPrefix(row, strings.Repeat(" ", statusWidth)), row)
		}
		assert.Equal(t,
			icon+" "+testName+"0s 278 matches "+warningIcon+" timing changes at about 0:14:09 (-8.0s)",
			strings.Join(strings.Fields(rendered), " "),
		)
	}
}

func Test_Progress_Shortens_Running_Tasks(t *testing.T) {
	rendered := renderProgress(t, 40, func(tracker *progress.Tracker) { tracker.SetValue(45) })

	assert.Equal(t, "45%  The Extrao…res - S01E02.eng.srt  0s", rendered)
}

func Test_Progress_Shows_Live_Details_While_Running(t *testing.T) {
	update := func(tracker *progress.Tracker) {
		tracker.SetValue(45)
		SetTrackerLiveDetail(tracker, "1.5MB/s")
		SetTrackerLiveDetail(tracker, "8.99MB/s")
	}
	assert.Equal(t, "45%  "+testName+"  0s     8.99MB/s", renderProgress(t, 100, update))
	assert.Equal(t, "45%  The Ex…E02.eng.srt  0s     8.99MB/s", renderProgress(t, 40, update))

	done := renderProgress(t, 100, func(tracker *progress.Tracker) {
		update(tracker)
		AddTrackerDetail(tracker, "detail")
		tracker.MarkAsDone()
	})
	assert.Equal(t, successIcon+"    "+testName+"  0s     detail", done)
}

func Test_FormatLine_Aligns_Details(t *testing.T) {
	message := "movie.mkv " + detailSeparator + "first" + detailSeparator + "second"
	done := ui.IconSuccess.String()

	for elapsed, want := range map[string]string{
		"4s":     "4s     first  second",
		"1m12s":  "1m12s  first  second",
		"1h1m1s": "1h1m1s  first  second",
	} {
		line := formatLine(testLine(message, done, elapsed), math.MaxInt)
		assert.Equal(t, successIcon+"    movie.mkv   "+want, text.StripEscape(line))
	}
}

func Test_FormatLine_Moves_Whole_Details_To_The_Next_Row(t *testing.T) {
	message := "movie.mkv      " + detailSeparator + "first" + detailSeparator + "! second one"

	line := formatLine(testLine(message, ui.IconSuccess.String(), "4s"), 35)

	assert.Equal(t, successIcon+"    movie.mkv        4s     first\n     ! second one", text.StripEscape(line))
}

func Test_FormatLine_Keeps_Erasing_Previous_Lines(t *testing.T) {
	erasing := strings.Repeat(text.CursorUp.Sprint()+text.EraseLine.Sprint(), 2)
	// Removes the ^C that the terminal shows on the line of the cursor.
	start := "\r" + text.EraseLine.Sprint()

	for _, status := range []string{"45%", ui.IconSuccess.String()} {
		line := testLine(testName, status, "1s")
		assert.Equal(t, start+erasing+formatLine(line, 30), formatLine(erasing+line, 30))
	}
	assert.Equal(t, start+erasing, formatLine(erasing, 30))
}

func Test_FormatLine_Fits_Any_Width(t *testing.T) {
	for _, name := range []string{testName, "映画の名前はとても長いです.mkv ", strings.Repeat("e\u0301", 40) + ".mkv "} {
		for width := 1; width < 60; width++ {
			running := formatLine(testLine(name, "45%", "1m2s"), width)
			assertFits(t, running, width)
			assert.NotContains(t, running, "\n")
			assert.NotContains(t, running, "…\u0301", "accents must stay with their letter")

			// Indented rows need room for a wide character.
			if width >= 4 {
				assertFits(t, formatLine(testLine(name, ui.IconSuccess.String(), "1m2s"), width), width)
			}
		}
	}
}

func Test_ShortenName_Keeps_Elapsed_Times_Aligned(t *testing.T) {
	// Padded to the length of a longer name.
	assert.Equal(t, "movie.srt"+strings.Repeat(" ", 11), shortenName("movie.srt"+strings.Repeat(" ", 50), 20))
}

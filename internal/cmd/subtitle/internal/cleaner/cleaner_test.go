package cleaner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/srt"
)

// golden is what must be left of testdata/dirty.srt.
const golden = "testdata/clean.srt"

func Test_Run_Cleans_File(t *testing.T) {
	srtPath := copyTestdataFile(t)
	want, err := os.ReadFile(golden)
	require.NoError(t, err)

	p := New(srtPath, false)
	p.SetTracker(newTestTracker())
	require.NoError(t, p.Run(t.Context()))

	got, err := os.ReadFile(srtPath)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	assert.Equal(t, Report{
		Cues: 51, Kept: 36, Merged: 1, Edited: 29, Descriptions: 18, Speakers: 6, Lyrics: 7, Tags: 8,
	}, p.Report())
	assert.NoFileExists(t, filepath.Join(filepath.Dir(srtPath), "_dirty.srt.bak"))
}

func Test_Run_Keeps_Original(t *testing.T) {
	srtPath := copyTestdataFile(t)
	original, err := os.ReadFile(srtPath)
	require.NoError(t, err)

	for range 3 {
		require.NoError(t, New(srtPath, true).SetTracker(newTestTracker()).Run(t.Context()))
	}

	dir := filepath.Dir(srtPath)
	backup, err := os.ReadFile(filepath.Join(dir, "_dirty.srt.bak"))
	require.NoError(t, err)
	assert.Equal(t, string(original), string(backup), "the first backup must never be replaced")
	assert.FileExists(t, filepath.Join(dir, "_dirty.srt.2.bak"))
	assert.FileExists(t, filepath.Join(dir, "_dirty.srt.3.bak"))
}

func Test_Run_Requires_Tracker(t *testing.T) {
	assert.EqualError(t, New("missing.srt", false).Run(t.Context()), "required tracker is not set")
}

// Files must stay as they are if they cannot be cleaned, even when originals are not kept.
func Test_Run_Does_Not_Change_Files_That_Fail(t *testing.T) {
	tests := map[string]struct {
		content string
		want    error
	}{
		"not a subtitle file": {content: "not a valid srt file\x00\x01\x02", want: srt.ErrNoCue},
		"empty":               {content: "", want: srt.ErrNoCue},
		"only descriptions":   {content: "1\n00:00:01,000 --> 00:00:02,000\n[music]\n", want: ErrNothingLeft},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.srt")
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o644))
			tracker := newTestTracker()

			err := New(path, false).SetTracker(tracker).Run(t.Context())

			require.ErrorIs(t, err, tt.want)
			assert.True(t, tracker.IsErrored())
			got, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, tt.content, string(got))
			files, err := os.ReadDir(filepath.Dir(path))
			require.NoError(t, err)
			assert.Len(t, files, 1, "no backup must be left")
		})
	}
}

func Test_Run_Reports_Missing_File(t *testing.T) {
	err := New(filepath.Join(t.TempDir(), "missing.srt"), false).SetTracker(newTestTracker()).Run(t.Context())

	assert.ErrorIs(t, err, os.ErrNotExist)
}

func Test_ReplaceFile_Reports_Errors(t *testing.T) {
	dir := t.TempDir()

	_, err := replaceFile(filepath.Join(dir, "missing.srt"), nil)
	require.ErrorContains(t, err, "failed to back up subtitle file")

	path := filepath.Join(dir, "test.srt")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0o644))
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, err = replaceFile(path, []byte("cleaned"))
	require.Error(t, err)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original", string(got))
}

func copyTestdataFile(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("testdata/dirty.srt")
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "dirty.srt")
	require.NoError(t, os.WriteFile(path, content, 0o644))
	return path
}

func newTestTracker() *progress.Tracker {
	tracker := &progress.Tracker{Message: "test", Total: 1}
	progress.NewWriter().AppendTracker(tracker)
	return tracker
}

func Test_Clean_Writes_Files_That_Programs_Can_Read(t *testing.T) {
	content := "1\r\n00:00:01,000 --> 00:00:02,000 X1:10\r\nHello\r\n\r\n7\r\n00:00:03,000 --> 00:00:04,1000\r\nBye\r\n"

	cleaned, _, err := Clean([]byte(content))

	require.NoError(t, err)
	assert.Equal(t, "\ufeff1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:03,000 --> 00:00:05,000\nBye\n", string(cleaned))
}

// A line break that was read in two parts used to end the cue.
func Test_Clean_Keeps_All_Text_With_Windows_Line_Breaks(t *testing.T) {
	cues := make([]srt.Cue, 2000)
	for i := range cues {
		// Lengths vary for line breaks to be anywhere in the buffer of a reader.
		cues[i] = srt.Cue{Start: 1, End: 2, Text: "First" + strings.Repeat("a", i%7) + "\nSecond"}
		cues[i].Start, cues[i].End = srtTime(2*i), srtTime(2*i+1)
	}
	content := srt.Format(cues)

	cleaned, report, err := Clean([]byte(strings.ReplaceAll(string(content), "\n", "\r\n")))

	require.NoError(t, err)
	assert.False(t, report.Changed())
	got, err := srt.Parse(cleaned)
	require.NoError(t, err)
	assert.Equal(t, cues, got)
}

package syncer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/srt"
	"github.com/jeremiergz/nas-cli/internal/config"
)

// testCues returns subtitles that all have different words.
func testCues(offset time.Duration) []srt.Cue {
	cues := make([]srt.Cue, 60)
	at := offset
	for i := range cues {
		at += time.Duration(4+i*i%7) * time.Second
		cues[i] = srt.Cue{Start: at, End: at + 2*time.Second, Text: fmt.Sprintf("<i>%d</i>", 1000+i)}
	}
	return cues
}

// fakeReference has a track for each round.
type fakeReference struct {
	tracks []aligner.Track
	reads  int
}

func (r *fakeReference) Read(_ context.Context, round int) (aligner.Track, bool, error) {
	r.reads++
	return r.tracks[round], round == len(r.tracks)-1, nil
}

func newReference(rounds ...[]srt.Cue) *fakeReference {
	r := &fakeReference{}
	for _, cues := range rounds {
		r.tracks = append(r.tracks, newTrack(aligner.English, cues))
	}
	return r
}

func run(t *testing.T, reference Reference) (*progress.Tracker, error) {
	t.Helper()
	config.WD = t.TempDir()
	config.UID, config.GID = os.Getuid(), os.Getgid()
	require.NoError(t, os.WriteFile(filepath.Join(config.WD, "Movie.eng.srt"), srt.Format(testCues(time.Minute)), 0o600))

	tracker := &progress.Tracker{Message: "Movie", Total: 100}
	err := New(
		"Movie.eng.srt",
		aligner.English,
		reference,
		"Movie.eng.srt",
	).SetTracker(tracker).Run(t.Context())
	return tracker, err
}

func fileNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(config.WD)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func Test_Run_Saves_Synchronized_Subtitles_And_Backup(t *testing.T) {
	want := testCues(0)

	tracker, err := run(t, newReference(want))

	require.NoError(t, err)
	assert.True(t, tracker.IsDone())
	assert.False(t, tracker.IsErrored())
	assert.Contains(t, tracker.Message, "-60.00s")

	content, err := os.ReadFile(filepath.Join(config.WD, "Movie.eng.srt"))
	require.NoError(t, err)
	assert.Equal(t, string(srt.Format(want)), string(content))

	assert.Equal(t, []string{"Movie.eng.srt", "_Movie.eng.srt.bak"}, fileNames(t))
	backup, err := os.ReadFile(filepath.Join(config.WD, "_Movie.eng.srt.bak"))
	require.NoError(t, err)
	assert.Equal(t, string(srt.Format(testCues(time.Minute))), string(backup))
}

func Test_Run_Changes_Nothing_When_Already_In_Sync(t *testing.T) {
	tracker, err := run(t, newReference(testCues(time.Minute)))

	require.NoError(t, err)
	assert.True(t, tracker.IsDone())
	assert.Contains(t, tracker.Message, "already in sync")
	assert.Equal(t, []string{"Movie.eng.srt"}, fileNames(t))
}

func Test_Run_Changes_Nothing_When_Uncertain(t *testing.T) {
	tracker, err := run(t, newReference(testCues(0)[:1]))

	assert.ErrorIs(t, err, aligner.ErrUncertain)
	assert.True(t, tracker.IsErrored())
	assert.Equal(t, []string{"Movie.eng.srt"}, fileNames(t))
}

func Test_Run_Reads_Only_What_Is_Needed(t *testing.T) {
	all := testCues(0)
	tests := map[string]struct {
		rounds [][]srt.Cue
		want   int
	}{
		"clear at first":        {rounds: [][]srt.Cue{all[:50], all, all}, want: 1},
		"nothing said at first": {rounds: [][]srt.Cue{nil, all, all}, want: 2},
		"few matches at first":  {rounds: [][]srt.Cue{all[:12], all[:50], all}, want: 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			reference := newReference(tt.rounds...)

			_, err := run(t, reference)

			require.NoError(t, err)
			assert.Equal(t, tt.want, reference.reads)
		})
	}
}

// Films with little dialogue may never be certain enough to stop early.
func Test_Run_Accepts_Less_Confidence_Once_Everything_Is_Read(t *testing.T) {
	few := testCues(0)[:20]
	reference := newReference(few[:4], few)

	_, err := run(t, reference)

	require.NoError(t, err)
	assert.Equal(t, 2, reference.reads)
}

func Test_Run_Warns_About_Cuts(t *testing.T) {
	// The video has five more seconds after the 50th subtitle.
	video := testCues(0)
	for i := 50; i < len(video); i++ {
		video[i].Start += 5 * time.Second
		video[i].End += 5 * time.Second
	}
	warning := fmt.Sprintf("timing changes at about 0:0%d:%02d (+5.0s)",
		int(video[50].Start.Minutes()), int(video[50].Start.Seconds())%60+1)

	tests := map[string]struct {
		rounds    [][]srt.Cue
		wantReads int
		want      string
	}{
		"complete":        {rounds: [][]srt.Cue{video}, wantReads: 1, want: warning},
		"confirmed":       {rounds: [][]srt.Cue{video, video, video, video}, wantReads: 1 + cutRounds, want: warning},
		"not confirmed":   {rounds: [][]srt.Cue{video, testCues(0), video}, wantReads: 2},
		"without any cut": {rounds: [][]srt.Cue{testCues(0), video}, wantReads: 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			reference := newReference(tt.rounds...)

			tracker, err := run(t, reference)

			require.NoError(t, err)
			assert.Equal(t, tt.wantReads, reference.reads)
			if tt.want == "" {
				assert.NotContains(t, tracker.Message, "timing changes")
			} else {
				assert.Contains(t, tracker.Message, tt.want)
			}
		})
	}
}

func Test_Describe_Highlights_Weak_Results(t *testing.T) {
	const high, low = 3 * aligner.MinConfidence, 3*aligner.MinConfidence - 1

	tests := map[string]struct {
		alignment aligner.Alignment
		want      string
	}{
		"reliable":             {aligner.Alignment{Ratio: 1, Matches: 5, Confidence: high}, pterm.Green("(5 matches)")},
		"low confidence":       {aligner.Alignment{Ratio: 1, Matches: 5, Confidence: low}, pterm.Yellow("(5 matches)")},
		"without common words": {aligner.Alignment{Ratio: 1, Confidence: high}, pterm.Yellow("(0 matches)")},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, "already in sync "+tt.want, describe(tt.alignment, false))
		})
	}
}

func Test_DescribeCuts_Fits_On_A_Line(t *testing.T) {
	cut := aligner.Cut{At: time.Hour + 2*time.Minute + 3*time.Second, Change: -2 * time.Second}

	assert.Equal(t, "timing changes at about 1:02:03 (-2.0s)", describeCuts([]aligner.Cut{cut}))
	assert.Equal(t, "timing changes at about 1:02:03 (-2.0s), 1:02:03 (-2.0s), 1:02:03 (-2.0s) and 2 more",
		describeCuts([]aligner.Cut{cut, cut, cut, cut, cut}))
}

func Test_WriteFile_Keeps_Previous_Backups(t *testing.T) {
	config.UID, config.GID = os.Getuid(), os.Getgid()
	path := filepath.Join(t.TempDir(), "Movie.eng.srt")
	for _, content := range []string{"original", "first", "second"} {
		require.NoError(t, writeFile(path, []byte(content)))
	}

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "second", string(content))

	backup, err := os.ReadFile(filepath.Join(filepath.Dir(path), "_Movie.eng.srt.bak"))
	require.NoError(t, err)
	assert.Equal(t, "original", string(backup))

	backups, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.bak"))
	require.NoError(t, err)
	assert.Len(t, backups, 2)
}

package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
)

func Test_SampleRounds_Are_Evenly_Spaced_And_Cover_The_Video(t *testing.T) {
	tests := map[string]struct {
		duration time.Duration
		// Samples per round.
		want []int
	}{
		"unknown duration": {},
		"few seconds":      {duration: 10 * time.Second, want: []int{1}},
		"short video":      {duration: 7 * time.Minute, want: []int{14}},
		"episode":          {duration: 20 * time.Minute, want: []int{10, 10, 20}},
		"long film":        {duration: 4*time.Hour + 11*time.Minute, want: []int{16, 16, 31, 63, 125, 251}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var counts []int
			var starts []time.Duration
			covered := time.Duration(0)
			for i, samples := range sampleRounds(tt.duration) {
				counts = append(counts, len(samples))
				for _, sample := range samples {
					starts = append(starts, sample.Start)
					covered += sample.End - sample.Start
				}

				slices.Sort(starts)
				for j := 2; j < len(starts); j++ {
					assert.Equal(t, starts[1]-starts[0], starts[j]-starts[j-1], "round %d", i)
				}
			}
			assert.Equal(t, tt.want, counts)
			assert.Equal(t, tt.duration, covered)
			assert.Len(t, slices.Compact(starts), len(starts))
		})
	}
}

func useCommands(t *testing.T, scripts map[string]string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("commands are replaced by shell scripts")
	}
	dir := t.TempDir()
	for name, script := range scripts {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755))
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func Test_AudioReference_Adds_Samples_At_Each_Round(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	useCommands(t, map[string]string{
		"ffmpeg": `for last; do :; done; head -c 32000 /dev/zero > "$last"`,
		// Says one word in each sample.
		"parakeet-cli": `echo call >> '` + calls + `'
shift 3
for file; do
  printf 'Processing file: %s\nSegments (1):\nTokens [1]:\n' "$file"
  echo '  [ 0] id=1 t0=50 t1=100 word_start=true "word"'
done >&2`,
	})
	var progress []float64
	reference := &AudioReference{
		Language:   aligner.English,
		Duration:   20 * time.Minute,
		OnProgress: func(p float64) { progress = append(progress, p) },
	}

	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			track, isComplete, err := reference.Read(t.Context(), 1)
			assert.NoError(t, err)
			assert.False(t, isComplete)
			assert.Equal(t, aligner.English, track.Language)
			assert.Len(t, track.Texts, 20)
			assert.Len(t, track.Parts, 20)
		})
	}
	wg.Wait()
	// The second round is as long as the first one.
	assert.InDelta(t, 1, progress[len(progress)-1], 0.001)
	secondRound := slices.Index(progress, 1) + 1
	assert.True(t, slices.IsSorted(progress[:secondRound]))
	assert.True(t, slices.IsSorted(progress[secondRound:]))
	assert.InDelta(t, 0.5, progress[secondRound], 0.02)

	track, isComplete, err := reference.Read(t.Context(), 2)

	require.NoError(t, err)
	assert.True(t, isComplete)
	require.Len(t, track.Parts, 40)
	require.Len(t, track.Texts, 40)
	for i, part := range track.Parts {
		assert.Equal(t, time.Duration(i)*sampleDuration, part.Start)
		assert.Equal(t, track.Texts[0].Start+part.Start, track.Texts[i].Start)
	}
	assert.InDelta(t, 1, progress[len(progress)-1], 0.001)

	content, err := os.ReadFile(calls)
	require.NoError(t, err)
	assert.Equal(t, "call\ncall\ncall\n", string(content), "each round is processed once")
}

func Test_AudioReference_Fails_Once(t *testing.T) {
	useCommands(t, map[string]string{"ffmpeg": "echo 'Invalid data' >&2; exit 1"})
	reference := &AudioReference{Duration: time.Hour, OnProgress: func(float64) {}}

	_, _, err := reference.Read(t.Context(), 0)
	assert.ErrorContains(t, err, "Invalid data")

	_, _, again := reference.Read(t.Context(), 0)
	assert.Same(t, err, again)

	_, _, err = (&AudioReference{}).Read(t.Context(), 0)
	assert.ErrorContains(t, err, "duration")
}

func Test_SubtitleReference_Is_Read_Once(t *testing.T) {
	want := errors.New("unreadable")
	reads := 0
	reference := NewSubtitleReference(func() (aligner.Track, error) {
		reads++
		return aligner.Track{}, want
	})

	for range 2 {
		_, isComplete, err := reference.Read(t.Context(), 0)
		assert.True(t, isComplete)
		assert.ErrorIs(t, err, want)
	}
	assert.Equal(t, 1, reads)
}

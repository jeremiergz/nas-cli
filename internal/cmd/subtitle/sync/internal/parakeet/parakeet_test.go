package parakeet

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hundredth = 10 * time.Millisecond

// useCommands replaces commands with shell scripts.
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

// Writes one second of audio to its last argument, or none for the sample that starts at 10 minutes.
const fakeFFmpeg = `for last; do :; done
size=32000
case "$*" in *"-ss 600.000 "*) size=78 ;; esac
head -c $size /dev/zero > "$last"
`

var testSamples = []Sample{
	{Start: 0, End: 30 * time.Second},
	{Start: 2 * time.Minute, End: 150 * time.Second},
	{Start: 10 * time.Minute, End: 630 * time.Second},
}

func Test_Transcribe_Returns_Timed_Words(t *testing.T) {
	output, err := filepath.Abs("testdata/output.txt")
	require.NoError(t, err)
	useCommands(t, map[string]string{
		"ffmpeg":       fakeFFmpeg,
		"parakeet-cli": "cat '" + output + "' >&2",
	})
	var progress []float64

	words, err := Transcribe(t.Context(), "model.bin", "video.mkv", 1, testSamples, func(p float64) {
		progress = append(progress, p)
	})

	require.NoError(t, err)
	// Nothing is said in the first sample, and the last one has no audio.
	start := 2*time.Minute + timeShift
	assert.Equal(t, []Word{
		{Start: start + 368*hundredth, End: start + 392*hundredth, Text: "Un"},
		{Start: start + 392*hundredth, End: start + 432*hundredth, Text: "conte"},
		{Start: start + 432*hundredth, End: start + 448*hundredth, Text: "sur"},
		{Start: start + 6248*hundredth, End: start + 6360*hundredth, Text: "l'arc-en-ciel."},
	}, words)
	assert.InDeltaSlice(t, []float64{0.2 / 3, 0.4 / 3, 0.2, 0.6, 1}, progress, 0.001)
}

func Test_ExtractAudio_Jumps_To_Samples(t *testing.T) {
	dir := t.TempDir()
	useCommands(t, map[string]string{"ffmpeg": fakeFFmpeg + `echo "$*" > "$last.args"`})

	chunks, err := extractAudio(t.Context(), dir, "video.mkv", 3, testSamples, func(float64) {})

	require.NoError(t, err)
	assert.Equal(t, []chunk{
		{path: filepath.Join(dir, "00000.wav"), start: 0},
		{path: filepath.Join(dir, "00001.wav"), start: 2 * time.Minute},
	}, chunks)
	args, err := os.ReadFile(filepath.Join(dir, "00001.wav.args"))
	require.NoError(t, err)
	// After the input, these options would make ffmpeg read the whole video.
	assert.Contains(t, string(args), "-ss 120.000 -t 30.000 -i video.mkv -map 0:3 ")
}

func Test_ExtractAudio_Shares_Cores_Between_Videos(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	useCommands(t, map[string]string{
		"ffmpeg": "echo start >> '" + log + "'; sleep 0.05; " + fakeFFmpeg + "echo end >> '" + log + "'",
	})
	samples := make([]Sample, 2*cap(extractions))
	for i := range samples {
		samples[i] = Sample{Start: time.Duration(i) * time.Minute, End: time.Duration(i)*time.Minute + time.Second}
	}

	var wg sync.WaitGroup
	for range 2 {
		dir := t.TempDir()
		wg.Go(func() {
			_, err := extractAudio(t.Context(), dir, "video.mkv", 1, samples, func(float64) {})
			assert.NoError(t, err)
		})
	}
	wg.Wait()

	content, err := os.ReadFile(log)
	require.NoError(t, err)
	running, highest, total := 0, 0, 0
	for line := range strings.Lines(string(content)) {
		if line == "start\n" {
			running++
			total++
		} else {
			running--
		}
		highest = max(highest, running)
	}
	assert.Equal(t, 2*len(samples), total)
	assert.LessOrEqual(t, highest, cap(extractions))
	assert.Empty(t, extractions)
}

func Test_Transcribe_Reports_Failures(t *testing.T) {
	tests := map[string]struct {
		ffmpeg, parakeet string
		want             string
	}{
		"audio extraction": {
			ffmpeg: "echo 'Invalid data' >&2; exit 1",
			want:   "Invalid data",
		},
		"speech recognition": {
			ffmpeg:   fakeFFmpeg,
			parakeet: "echo 'error: failed to load Parakeet model' >&2; exit 1",
			want:     "failed to load Parakeet model",
		},
		"missing chunk": {
			ffmpeg:   fakeFFmpeg,
			parakeet: "printf 'Processing file: 00000.wav\\nSegments (0):\\nProcessing file: 00001.wav\\n' >&2",
			want:     "only 1 of 2 audio chunks were processed",
		},
		"unknown format": {
			ffmpeg:   fakeFFmpeg,
			parakeet: `echo '{"words": []}' >&2`,
			want:     ErrUnexpectedOutput.Error(),
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			useCommands(t, map[string]string{"ffmpeg": tt.ffmpeg, "parakeet-cli": tt.parakeet})

			_, err := Transcribe(t.Context(), "model.bin", "video.mkv", 1, testSamples, func(float64) {})

			assert.ErrorContains(t, err, tt.want)
		})
	}
}

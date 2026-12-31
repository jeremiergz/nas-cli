package syncer

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/samber/lo"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/parakeet"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/srt"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

const (
	// Many short samples cover more scenes than a few long ones.
	sampleDuration = 30 * time.Second

	// For the first round. Short videos have a single round with everything.
	minSamples = 8
)

// Reference is what subtitles are matched against.
type Reference interface {
	// Read returns what is known after a round, starting from 0. Each round adds to the previous ones,
	// until isComplete is true.
	Read(ctx context.Context, round int) (track aligner.Track, isComplete bool, err error)
}

type subtitleReference func() (aligner.Track, error)

// NewSubtitleReference returns a reference with a single round. It calls read at most once.
func NewSubtitleReference(read func() (aligner.Track, error)) Reference {
	return subtitleReference(sync.OnceValues(read))
}

func (r subtitleReference) Read(context.Context, int) (aligner.Track, bool, error) {
	track, err := r()
	return track, true, err
}

// AudioReference is what is said in an audio stream.
// Transcribing a whole film takes minutes, so it starts with a few samples and adds more at each round.
type AudioReference struct {
	ModelPath string
	VideoPath string
	Stream    int
	Language  string
	Duration  time.Duration

	// OnProgress is given a value between 0 and 1. It goes back when another round is needed, as most of the time,
	// the first one is enough.
	OnProgress func(float64)

	mu     sync.Mutex
	tracks []aligner.Track
	err    error
}

// Read can be called concurrently, but only transcribes each round once.
func (r *AudioReference) Read(ctx context.Context, round int) (aligner.Track, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rounds := sampleRounds(r.Duration)
	if len(rounds) == 0 {
		return aligner.Track{}, false, errors.New("the duration of the video is unknown")
	}
	for r.err == nil && len(r.tracks) <= round {
		r.err = r.transcribeNext(ctx, rounds)
	}
	if r.err != nil {
		return aligner.Track{}, false, r.err
	}
	return r.tracks[round], round == len(rounds)-1, nil
}

func (r *AudioReference) transcribeNext(ctx context.Context, rounds [][]parakeet.Sample) error {
	round := len(r.tracks)
	samples := rounds[round]
	done, total := lo.SumBy(rounds[:round], samplesCount), lo.SumBy(rounds[:round+1], samplesCount)

	words, err := parakeet.Transcribe(ctx, r.ModelPath, r.VideoPath, r.Stream, samples, func(progress float64) {
		r.OnProgress((float64(done) + progress*float64(len(samples))) / float64(total))
	})
	if err != nil {
		return err
	}

	track := aligner.Track{Language: r.Language}
	if round > 0 {
		previous := r.tracks[round-1]
		track.Texts, track.Parts = slices.Clone(previous.Texts), slices.Clone(previous.Parts)
	}
	for _, word := range words {
		track.Texts = append(track.Texts, aligner.Text(word))
	}
	for _, sample := range samples {
		track.Parts = append(track.Parts, aligner.Part(sample))
	}
	slices.SortStableFunc(track.Texts, func(a, b aligner.Text) int { return cmp.Compare(a.Start, b.Start) })
	slices.SortFunc(track.Parts, func(a, b aligner.Part) int { return cmp.Compare(a.Start, b.Start) })
	r.tracks = append(r.tracks, track)
	return nil
}

func samplesCount(samples []parakeet.Sample) int {
	return len(samples)
}

// sampleRounds splits a video into samples, and spreads them over rounds. After each round,
// the samples so far are evenly spaced, and there are about twice as many as before.
func sampleRounds(duration time.Duration) [][]parakeet.Sample {
	count := int((duration + sampleDuration - 1) / sampleDuration)
	if count <= 0 {
		return nil
	}

	interval, roundsCount := 1, 1
	for count/(2*interval) >= minSamples {
		interval *= 2
		roundsCount++
	}

	rounds := make([][]parakeet.Sample, roundsCount)
	for i := range count {
		round := 0
		// The first round takes the middle of each interval, as films start and end with credits.
		if i%interval != interval/2 {
			// The next ones halve the interval.
			round = 1
			for i%(interval>>round) != 0 {
				round++
			}
		}
		start := time.Duration(i) * sampleDuration
		rounds[round] = append(rounds[round], parakeet.Sample{Start: start, End: min(start+sampleDuration, duration)})
	}
	return rounds
}

// ReadSubtitleStream returns the texts of a subtitle stream.
func ReadSubtitleStream(ctx context.Context, videoPath string, streamIndex int, language string) (aligner.Track, error) {
	ffmpeg := exec.CommandContext(ctx, cmdutil.CommandFFmpeg,
		"-nostdin",
		"-v", "error",
		"-i", videoPath,
		"-map", fmt.Sprintf("0:%d", streamIndex),
		"-f", "srt",
		"pipe:1",
	)
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ffmpeg.Stdout, ffmpeg.Stderr = stdout, stderr
	if err := ffmpeg.Run(); err != nil {
		return aligner.Track{}, util.ErrorFromStrings(fmt.Errorf("failed to extract subtitles: %w", err), stderr.String())
	}

	cues, err := srt.Parse(stdout.Bytes())
	if err != nil {
		return aligner.Track{}, fmt.Errorf("failed to read extracted subtitles: %w", err)
	}
	return newTrack(language, cues), nil
}

// ReadSubtitleFile returns the texts of a subtitle file.
func ReadSubtitleFile(path, language string) (aligner.Track, error) {
	cues, err := readCues(path)
	if err != nil {
		return aligner.Track{}, err
	}
	return newTrack(language, cues), nil
}

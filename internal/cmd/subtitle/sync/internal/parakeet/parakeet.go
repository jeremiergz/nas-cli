// Package parakeet recognizes speech in videos by running the Parakeet model with parakeet-cli.
package parakeet

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

const (
	// Share of the progress bar.
	extractionShare = 0.2

	// The model reports words this early, as measured on synthetic speech in both languages.
	timeShift = 220 * time.Millisecond

	// Half a second, in bytes. Samples past the end of the audio are shorter.
	minAudioSize = 16_000
)

// One slot per core, shared by all videos.
var extractions = make(chan struct{}, runtime.GOMAXPROCS(0))

// A single slot, as the model uses the whole GPU.
var recognition = make(chan struct{}, 1)

// ErrUnexpectedOutput most likely means that the output format of parakeet-cli has changed.
var ErrUnexpectedOutput = errors.New("could not find word times in the output of " + cmdutil.CommandParakeet)

// Word is a word said in a video, with its punctuation.
type Word struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

// Sample is a part of a video to transcribe.
type Sample struct {
	Start time.Duration
	End   time.Duration
}

// chunk is the audio of a sample.
type chunk struct {
	path  string
	start time.Duration
}

// Transcribe returns the words said in samples of an audio stream. Progress goes from 0 to 1.
func Transcribe(
	ctx context.Context,
	modelPath, videoPath string,
	streamIndex int,
	samples []Sample,
	onProgress func(float64),
) (words []Word, err error) {
	dir, err := os.MkdirTemp("", "nas-cli-sync-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	chunks, err := extractAudio(ctx, dir, videoPath, streamIndex, samples, func(progress float64) {
		onProgress(extractionShare * progress)
	})
	if err != nil {
		return nil, err
	}

	return recognize(ctx, modelPath, chunks, func(progress float64) {
		onProgress(extractionShare + (1-extractionShare)*progress)
	})
}

// extractAudio writes each sample to a file in dir, skipping those without audio.
func extractAudio(
	ctx context.Context,
	dir, videoPath string,
	streamIndex int,
	samples []Sample,
	onProgress func(float64),
) ([]chunk, error) {
	chunks := make([]chunk, len(samples))
	var mu sync.Mutex
	extracted := 0

	eg, ctx := cmdutil.NewGroupWithContext(ctx, cmdutil.LimitOrDefault(cap(extractions)))
	for i, sample := range samples {
		chunks[i] = chunk{path: filepath.Join(dir, fmt.Sprintf("%05d.wav", i)), start: sample.Start}
		eg.Go(func() error {
			select {
			case extractions <- struct{}{}:
				defer func() { <-extractions }()
			case <-ctx.Done():
				return ctx.Err()
			}

			if err := extractSample(ctx, chunks[i].path, videoPath, streamIndex, sample); err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			extracted++
			onProgress(float64(extracted) / float64(len(samples)))
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	return slices.DeleteFunc(chunks, func(c chunk) bool {
		info, err := os.Stat(c.path)
		return err != nil || info.Size() < minAudioSize
	}), nil
}

// extractSample writes 16 kHz mono audio, which is what the model expects.
func extractSample(ctx context.Context, path, videoPath string, streamIndex int, sample Sample) error {
	ffmpeg := exec.CommandContext(ctx, cmdutil.CommandFFmpeg,
		"-nostdin",
		"-v", "error",
		// Before the input, to jump to the sample instead of reading everything before it.
		"-ss", formatSeconds(sample.Start),
		"-t", formatSeconds(sample.End-sample.Start),
		"-i", videoPath,
		"-map", fmt.Sprintf("0:%d", streamIndex),
		// Fills gaps with silence, or what follows them would be early.
		"-af", "aresample=async=1:first_pts=0",
		"-ac", "1",
		"-ar", "16000",
		path,
	)
	if output, err := ffmpeg.CombinedOutput(); err != nil {
		return util.ErrorFromStrings(fmt.Errorf("failed to extract audio: %w", err), string(output))
	}
	return nil
}

func formatSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

// recognize runs a single command for all chunks, as loading the model is slow.
func recognize(ctx context.Context, modelPath string, chunks []chunk, onProgress func(float64)) ([]Word, error) {
	if len(chunks) == 0 {
		return nil, nil
	}

	select {
	case recognition <- struct{}{}:
		defer func() { <-recognition }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	args := []string{"--model", modelPath, "--print-segments"}
	for _, chunk := range chunks {
		args = append(args, chunk.path)
	}
	parakeet := exec.CommandContext(ctx, cmdutil.CommandParakeet, args...)

	p := &parser{chunks: chunks}
	var messages []string
	err := runReading(parakeet, parakeet.StderrPipe, func(line string) {
		if p.parseLine(line) {
			onProgress(float64(p.finishedChunks) / float64(len(chunks)))
		} else if strings.Contains(line, "error") {
			messages = append(messages, line)
		}
	})
	if err == nil && p.finishedChunks < len(chunks) {
		// The command succeeds even if it could not read some files.
		err = fmt.Errorf("only %d of %d audio chunks were processed", p.finishedChunks, len(chunks))
		if p.finishedChunks == 0 && len(messages) == 0 {
			err = ErrUnexpectedOutput
		}
	}
	if err != nil {
		return nil, util.ErrorFromStrings(
			fmt.Errorf("failed to recognize speech: %w", err),
			strings.Join(messages, "\n"),
		)
	}
	return p.words, nil
}

// runReading runs a command and calls onLine for each line of the given output.
func runReading(cmd *exec.Cmd, output func() (io.ReadCloser, error), onLine func(line string)) error {
	pipe, err := output()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	scanner := bufio.NewScanner(pipe)
	// All the text of a chunk is on a single line.
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		onLine(scanner.Text())
	}
	scanErr := scanner.Err()
	if scanErr != nil {
		// Otherwise, it would wait forever for its output to be read.
		_ = cmd.Process.Kill()
	}
	return errors.Join(scanErr, cmd.Wait())
}

// parser reads the output of parakeet-cli, where each chunk has segments made of tokens.
type parser struct {
	chunks []chunk
	words  []Word

	startedChunks  int
	finishedChunks int

	// What is left to read in the current chunk, and in its current segment.
	segments int
	tokens   int
}

var (
	segmentsRegexp = regexp.MustCompile(`^Segments \((\d+)\):$`)
	tokensRegexp   = regexp.MustCompile(`^Tokens \[(\d+)\]:$`)
	// t0 and t1 are in hundredths of a second.
	tokenRegexp = regexp.MustCompile(`^\s*\[\s*\d+\] id=.* t0=\s*(\d+) t1=\s*(\d+) word_start=(true|false) "(.*)"$`)
)

// parseLine returns true for the last line of a chunk.
func (p *parser) parseLine(line string) (isChunkFinished bool) {
	if strings.HasPrefix(line, "Processing file: ") {
		p.startedChunks++
		p.segments, p.tokens = 0, 0
		return false
	}
	if p.startedChunks == 0 || p.startedChunks > len(p.chunks) {
		return false
	}

	if matches := segmentsRegexp.FindStringSubmatch(line); matches != nil {
		p.segments, _ = strconv.Atoi(matches[1])
		return p.finishChunk()
	}
	if matches := tokensRegexp.FindStringSubmatch(line); matches != nil && p.segments > 0 {
		p.tokens, _ = strconv.Atoi(matches[1])
		return p.finishSegment()
	}
	if matches := tokenRegexp.FindStringSubmatch(line); matches != nil && p.tokens > 0 {
		p.addToken(matches[1], matches[2], matches[3] == "true", matches[4])
		p.tokens--
		return p.finishSegment()
	}
	return false
}

func (p *parser) finishSegment() bool {
	if p.tokens > 0 {
		return false
	}
	p.segments--
	return p.finishChunk()
}

func (p *parser) finishChunk() bool {
	if p.segments > 0 {
		return false
	}
	p.finishedChunks++
	return true
}

// addToken adds a word, or the next part of the last one.
func (p *parser) addToken(start, end string, isWordStart bool, text string) {
	at := func(value string) time.Duration {
		hundredths, _ := strconv.Atoi(value)
		return p.chunks[p.startedChunks-1].start + time.Duration(hundredths)*10*time.Millisecond + timeShift
	}

	// The model uses "▁" for spaces.
	text = strings.TrimPrefix(text, "▁")
	if isWordStart || len(p.words) == 0 {
		p.words = append(p.words, Word{Start: at(start), End: at(end), Text: text})
		return
	}
	last := &p.words[len(p.words)-1]
	last.Text += text
	last.End = max(last.End, at(end))
}

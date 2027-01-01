package extractor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"

	"github.com/jeremiergz/nas-cli/internal/config"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	_ svc.Runnable = (*process)(nil)
)

// SubtitleStream represents a subtitle track within an MKV file.
type SubtitleStream struct {
	// CodecName is the subtitle codec, e.g. "subrip", "ass".
	CodecName string
	// Encoding is the subtitle encoding, e.g. "UTF-8", "ISO-8859-1".
	Encoding string
	// Forced indicates whether this is a forced subtitle track.
	Forced bool
	// Lang is the ISO 639-2/3 language tag (e.g. "eng", "fre"). Falls back to "und".
	Lang string
	// SubtitleIndex is the 0-based position among subtitle streams (used as 0:s:N in ffmpeg).
	SubtitleIndex int
	// Title is the optional stream title tag, e.g. "English (SDH)".
	Title string
}

// OutputFilenames returns the name of the .srt file of each stream of given video: "<name>.<language>.srt", or
// "<name>.<language>.forced.srt" for forced subtitles. A number is added to the next ones in the same language.
func OutputFilenames(inputFile string, streams []SubtitleStream) []string {
	filenames := make([]string, len(streams))
	counts := map[string]int{}
	for i, stream := range streams {
		name := strings.TrimSuffix(inputFile, filepath.Ext(inputFile)) + "." + stream.Lang
		if stream.Forced {
			name += ".forced"
		}
		counts[name]++
		if count := counts[name]; count > 1 {
			name = fmt.Sprintf("%s.%d", name, count)
		}
		filenames[i] = name + ".srt"
	}
	return filenames
}

type process struct {
	duration  int64 // Nanoseconds.
	inputFile string
	streams   []SubtitleStream
	tracker   *progress.Tracker
	w         io.Writer
}

func New(inputFile string, streams []SubtitleStream, duration int64) svc.Runnable {
	return &process{
		duration:  duration,
		inputFile: inputFile,
		streams:   streams,
		w:         os.Stdout,
	}
}

func (p *process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	inputPath := filepath.Join(config.WD, p.inputFile)

	outputFilenames := OutputFilenames(p.inputFile, p.streams)
	for i, stream := range p.streams {
		// Written under a temporary name, so that an existing file is only replaced by a complete one.
		tmpPath := filepath.Join(config.WD, "."+outputFilenames[i]+".tmp")

		args := []string{
			"-y",
			"-v", "error",
			"-i", inputPath,
			"-map", fmt.Sprintf("0:s:%d", stream.SubtitleIndex),
			"-progress", "pipe:1",
			"-f", "srt",
			tmpPath,
		}

		ffmpeg := exec.CommandContext(ctx, cmdutil.CommandFFmpeg, args...)

		stdoutPipe, err := ffmpeg.StdoutPipe()
		if err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to create progress pipe for %s: %w", p.inputFile, err)
		}
		bufErr := new(bytes.Buffer)
		ffmpeg.Stderr = bufErr

		if err := ffmpeg.Start(); err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to start ffmpeg for %s: %w", p.inputFile, err)
		}

		baseVal := int64(i * 100 / len(p.streams))
		perStream := int64(100 / len(p.streams))
		durationUS := p.duration / 1000

		scanner := bufio.NewScanner(stdoutPipe)
		for scanner.Scan() {
			line := scanner.Text()
			if after, ok := strings.CutPrefix(line, "out_time_us="); ok {
				if durationUS > 0 {
					if val, err := strconv.ParseInt(after, 10, 64); err == nil {
						frac := min(val*perStream/durationUS, perStream)
						p.tracker.SetValue(baseVal + frac)
					}
				}
			}
		}

		if err := ffmpeg.Wait(); err != nil {
			p.tracker.MarkAsErrored()
			_ = os.Remove(tmpPath)
			return util.ErrorFromStrings(
				fmt.Errorf("failed to extract %s subtitle from %s: %w", stream.Lang, p.inputFile, err),
				bufErr.String(),
			)
		}

		err = fsutil.SetOwnerAndMode(tmpPath, config.UID, config.GID, config.FileMode)
		if err == nil {
			err = fsutil.Replace(filepath.Join(config.WD, outputFilenames[i]), tmpPath)
		}
		if err != nil {
			p.tracker.MarkAsErrored()
			_ = os.Remove(tmpPath)
			return err
		}

		p.tracker.SetValue(int64((i + 1) * 100 / len(p.streams)))
	}

	p.tracker.MarkAsDone()
	return nil
}

func (p *process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

func (p *process) SetOutput(out io.Writer) svc.Runnable {
	p.w = out
	return p
}

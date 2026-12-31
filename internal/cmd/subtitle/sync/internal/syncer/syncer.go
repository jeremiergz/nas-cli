package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/srt"
	"github.com/jeremiergz/nas-cli/internal/config"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	_ svc.Runnable = (*process)(nil)
)

// Reading stops early from this confidence. It is well above the minimum because with less,
// a few samples can give the right alignment but be off by a second.
const sufficientConfidence = 100

// Rounds read after finding cuts, to confirm them and to know better where they are.
const cutRounds = 2

type process struct {
	outFile      string
	reference    Reference
	subtitle     string
	subtitleLang string
	tracker      *progress.Tracker
	w            io.Writer
}

type result struct {
	alignment aligner.Alignment
	cuts      []aligner.Cut
	isChanged bool
}

// New returns a process that saves the synchronized subtitle file to outFile, keeping any existing one as a backup.
func New(subtitle, subtitleLang string, reference Reference, outFile string) svc.Runnable {
	return &process{
		outFile:      outFile,
		reference:    reference,
		subtitle:     subtitle,
		subtitleLang: subtitleLang,
		w:            os.Stdout,
	}
}

func (p *process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	r, err := p.synchronize(ctx)
	if err != nil {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("failed to synchronize %s: %w", p.subtitle, err)
	}

	p.tracker.UpdateMessage(fmt.Sprintf("%s %s ", p.tracker.Message, describe(r.alignment, r.isChanged)))
	if len(r.cuts) > 0 {
		cmdutil.AddTrackerNotice(p.tracker, describeCuts(r.cuts))
	}
	p.tracker.MarkAsDone()
	return nil
}

func (p *process) synchronize(ctx context.Context) (result, error) {
	cues, err := readCues(filepath.Join(config.WD, p.subtitle))
	if err != nil {
		return result{}, err
	}

	alignment, cuts, err := p.align(ctx, newTrack(p.subtitleLang, cues))
	if errors.Is(err, aligner.ErrUncertain) {
		return result{}, fmt.Errorf("%w (confidence is %.0f, at least %d is required)",
			err, alignment.Confidence, aligner.MinConfidence)
	}
	if err != nil {
		return result{}, err
	}

	outPath := filepath.Join(config.WD, p.outFile)
	content := srt.Format(srt.Retime(cues, alignment.Convert))
	if current, err := readCues(outPath); err == nil && bytes.Equal(srt.Format(current), content) {
		return result{alignment: alignment, cuts: cuts}, nil
	}
	return result{alignment: alignment, cuts: cuts, isChanged: true}, writeFile(outPath, content)
}

// align only reads as much of the reference as needed.
func (p *process) align(ctx context.Context, subtitles aligner.Track) (aligner.Alignment, []aligner.Cut, error) {
	lastRound := -1
	for round := 0; ; round++ {
		reference, isComplete, err := p.reference.Read(ctx, round)
		if err != nil {
			return aligner.Alignment{}, nil, err
		}

		alignment, err := aligner.Align(subtitles, reference)
		isUncertain := errors.Is(err, aligner.ErrUncertain)
		if err != nil && (isComplete || !isUncertain) {
			return alignment, nil, err
		}
		if !isComplete && alignment.Confidence < sufficientConfidence {
			continue
		}

		cuts, err := aligner.FindCuts(subtitles, reference, alignment)
		if err != nil || len(cuts) == 0 || isComplete || round == lastRound {
			return alignment, cuts, err
		}
		if lastRound < 0 {
			lastRound = round + cutRounds
		}
	}
}

func (p *process) SetOutput(w io.Writer) svc.Runnable {
	p.w = w
	return p
}

func (p *process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

func describe(alignment aligner.Alignment, isChanged bool) string {
	description := "already in sync"
	if isChanged {
		description = fmt.Sprintf("%+.2fs", alignment.Offset.Seconds())
		if alignment.Ratio != 1 {
			description += fmt.Sprintf(", speed %+.1f%%", (1/alignment.Ratio-1)*100)
		}
	}

	style := pterm.Green
	// Without common words, only the times when people speak were matched.
	if alignment.Matches == 0 || alignment.Confidence < 3*aligner.MinConfidence {
		style = pterm.Yellow
	}
	return fmt.Sprintf("%s %s", description, style(fmt.Sprintf("(%d matches)", alignment.Matches)))
}

// describeCuts only gives the first ones, to fit on a line.
func describeCuts(cuts []aligner.Cut) string {
	const maxCuts = 3

	var descriptions []string
	for _, cut := range cuts[:min(maxCuts, len(cuts))] {
		at := int(cut.At.Seconds())
		descriptions = append(descriptions,
			fmt.Sprintf("%d:%02d:%02d (%+.1fs)", at/3600, at/60%60, at%60, cut.Change.Seconds()))
	}
	description := "timing changes at about " + strings.Join(descriptions, ", ")
	if others := len(cuts) - maxCuts; others > 0 {
		description += fmt.Sprintf(" and %d more", others)
	}
	return description
}

func readCues(path string) ([]srt.Cue, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read subtitles: %w", err)
	}
	return srt.Parse(data)
}

func newTrack(language string, cues []srt.Cue) aligner.Track {
	track := aligner.Track{Language: language, Texts: make([]aligner.Text, len(cues))}
	for i, cue := range cues {
		track.Texts[i] = aligner.Text{Start: cue.Start, End: cue.End, Text: cue.PlainText()}
	}
	return track
}

// writeFile backs up any existing file, with the same name as when cleaning subtitles.
func writeFile(path string, content []byte) (err error) {
	dir, name := filepath.Split(path)
	file, err := os.CreateTemp(dir, "."+strings.TrimSuffix(name, filepath.Ext(name))+".*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create subtitle file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()

	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("failed to write subtitle file: %w", err)
	}
	if err := fsutil.SetOwnerAndMode(file.Name(), config.UID, config.GID, config.FileMode); err != nil {
		return err
	}

	backupPath := filepath.Join(dir, fmt.Sprintf("_%s.bak", name))
	if _, err := os.Stat(backupPath); err == nil {
		// The first backup is the original file: it must not be overwritten.
		backupPath = filepath.Join(dir, fmt.Sprintf("_%s.%s.bak", name, time.Now().Format("20060102150405")))
	}
	backupErr := os.Rename(path, backupPath)
	if backupErr != nil && !errors.Is(backupErr, os.ErrNotExist) {
		return fmt.Errorf("failed to backup subtitle file: %w", backupErr)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		err = fmt.Errorf("failed to save subtitle file: %w", err)
		if backupErr == nil {
			if restoreErr := os.Rename(backupPath, path); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to restore subtitle file: %w", restoreErr))
			}
		}
		return err
	}
	return nil
}

// Package cleaner removes what is only meant for the deaf and hard of hearing from subtitle files.
package cleaner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/jedib0t/go-pretty/v6/progress"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/srt"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	_ svc.Runnable = (*Process)(nil)
)

// ErrNothingLeft is returned for files that only have sound descriptions or lyrics. They are not changed, as a file
// without subtitles is not valid.
var ErrNothingLeft = errors.New("no subtitle would be left")

// Some programs need it to read the file as UTF-8.
const byteOrderMark = "\ufeff"

// Process cleans a subtitle file.
type Process struct {
	filePath     string
	keepOriginal bool
	report       Report
	tracker      *progress.Tracker
	w            io.Writer
}

func New(filePath string, keepOriginal bool) *Process {
	return &Process{
		filePath:     filePath,
		keepOriginal: keepOriginal,
		w:            os.Stdout,
	}
}

func (p *Process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	if err := p.clean(); err != nil {
		p.tracker.MarkAsErrored()
		return err
	}

	p.tracker.MarkAsDone()
	return nil
}

func (p *Process) clean() error {
	data, err := os.ReadFile(p.filePath)
	if err != nil {
		return err
	}

	cleaned, report, err := Clean(data)
	if err != nil {
		return err
	}

	backupFilePath, err := replaceFile(p.filePath, cleaned)
	if err != nil {
		return err
	}
	p.report = report

	if !p.keepOriginal {
		if err := os.Remove(backupFilePath); err != nil {
			return fmt.Errorf("failed to remove backup: %w", err)
		}
	}
	return nil
}

// Report tells what was done, once the process has run.
func (p *Process) Report() Report {
	return p.report
}

func (p *Process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

func (p *Process) SetOutput(out io.Writer) svc.Runnable {
	p.w = out
	return p
}

// Clean returns the content of a subtitle file without sound descriptions, speaker names, lyrics marked as music, and
// formatting other than italics.
func Clean(data []byte) ([]byte, Report, error) {
	cues, err := srt.Parse(data)
	if err != nil {
		return nil, Report{}, err
	}

	cues, report := cleanCues(cues)
	if len(cues) == 0 {
		return nil, Report{}, ErrNothingLeft
	}

	content := append([]byte(byteOrderMark), srt.Format(cues)...)
	// The last cue does not need to be separated from the next one.
	return content[:len(content)-1], report, nil
}

// replaceFile replaces the file at path, keeping the original as a backup.
// If it fails, the original is put back in place.
func replaceFile(path string, content []byte) (backupFilePath string, err error) {
	backupFilePath = fsutil.BackupPath(path)
	if err := os.Rename(path, backupFilePath); err != nil {
		return "", fmt.Errorf("failed to back up subtitle file: %w", err)
	}

	if err := os.WriteFile(path, content, 0o666); err != nil {
		err = fmt.Errorf("failed to write subtitle file: %w", err)
		return "", errors.Join(err, fsutil.Restore(path, backupFilePath))
	}

	return backupFilePath, nil
}

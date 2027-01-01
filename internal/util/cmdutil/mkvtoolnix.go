package cmdutil

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/ui"
)

const (
	// Exit code of the MKVToolNix commands when their output is complete but they printed warnings.
	mkvToolNixWarningExitCode = 1

	// Precedes warnings when --gui-mode is set, whatever the language of the messages.
	mkvToolNixWarningPrefix = "#GUI#warning "
)

// MKVToolNixWarnings tells warnings from failures in the result of an MKVToolNix command.
//
// If the command completed with warnings, they are returned with a nil error. As its output may still be
// flawed, callers must keep the original files. Otherwise, err is returned as is.
func MKVToolNixWarnings(ctx context.Context, err error, output *SyncBuffer) ([]string, error) {
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != mkvToolNixWarningExitCode || ctx.Err() != nil {
		return nil, err
	}

	var warnings []string
	for line := range strings.Lines(output.String()) {
		if warning, ok := strings.CutPrefix(strings.TrimSpace(line), mkvToolNixWarningPrefix); ok {
			// Paths in the working directory are easier to read without it.
			warnings = append(warnings, strings.ReplaceAll(warning, config.WD+string(filepath.Separator), ""))
		}
	}
	if len(warnings) == 0 {
		warnings = []string{"completed with warnings"}
	}

	return warnings, nil
}

// SetTrackerLiveDetail shows a detail after the elapsed time of given tracker, until it is done. It replaces the previous
// one.
func SetTrackerLiveDetail(tracker *progress.Tracker, detail string) {
	name, _, _ := strings.Cut(tracker.Message, liveSeparator)
	tracker.UpdateMessage(name + liveSeparator + detail)
}

// AddTrackerDetail shows a detail after the elapsed time of given tracker, once it is done.
func AddTrackerDetail(tracker *progress.Tracker, detail string) {
	tracker.UpdateMessage(tracker.Message + detailSeparator + detail)
}

// AddTrackerNotice adds a detail shown as a warning.
func AddTrackerNotice(tracker *progress.Tracker, notice string) {
	AddTrackerDetail(tracker, ui.IconWarning.Label(pterm.Yellow(notice)))
}

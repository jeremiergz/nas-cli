package cmdutil

import (
	"context"
	"fmt"
	"os/exec"
	"testing"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/ui"
)

func Test_MKVToolNixWarnings(t *testing.T) {
	exitWith := func(code int) error {
		return exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	}
	previousWD := config.WD
	config.WD = "/media"
	t.Cleanup(func() { config.WD = previousWD })
	output := &SyncBuffer{}
	_, _ = fmt.Fprint(output, "#GUI#warning '/media/a.srt' first\r\n#GUI#progress 100%\n#GUI#warning second\n")

	warnings, err := MKVToolNixWarnings(t.Context(), nil, output)
	assert.NoError(t, err)
	assert.Empty(t, warnings)

	warnings, err = MKVToolNixWarnings(t.Context(), exitWith(1), output)
	assert.NoError(t, err)
	assert.Equal(t, []string{"'a.srt' first", "second"}, warnings)

	warnings, err = MKVToolNixWarnings(t.Context(), exitWith(1), &SyncBuffer{})
	assert.NoError(t, err)
	assert.NotEmpty(t, warnings, "warnings must be reported even when their text is unknown")

	_, err = MKVToolNixWarnings(t.Context(), exitWith(2), output)
	assert.Error(t, err)

	_, err = MKVToolNixWarnings(t.Context(), exec.ErrNotFound, output)
	assert.ErrorIs(t, err, exec.ErrNotFound)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = MKVToolNixWarnings(ctx, exitWith(1), output)
	assert.Error(t, err, "an interrupted command is not complete")
}

func Test_AddTrackerNotice(t *testing.T) {
	// The name stays padded, as notices are shown after the elapsed time.
	tracker := &progress.Tracker{Message: "movie.mkv    "}

	AddTrackerNotice(tracker, "first")
	AddTrackerNotice(tracker, "second")

	assert.Equal(t,
		"movie.mkv    "+
			detailSeparator+ui.IconWarning.Label(pterm.Yellow("first"))+
			detailSeparator+ui.IconWarning.Label(pterm.Yellow("second")),
		tracker.Message)
}

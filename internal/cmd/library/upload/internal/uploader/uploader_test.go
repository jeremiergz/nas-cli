package uploader

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

func Test_GetRsyncProgress_Returns_Latest(t *testing.T) {
	output := "movie.mkv\n     32,768   0%    0.00kB/s    0:00:00\r  9,437,184  45%    8.99MB/s    0:00:01\r"

	progress, err := getRsyncProgress(output)
	assert.NoError(t, err)
	assert.Equal(t, 45, progress)

	_, err = getRsyncProgress("sending incremental file list")
	assert.Error(t, err)
}

func Test_NewRsyncCommand_Uploads_To_Directory_With_Spaces(t *testing.T) {
	if _, err := exec.LookPath(cmdutil.CommandRsync); err != nil {
		t.Skip("rsync is not installed")
	}

	dir := t.TempDir()

	// Stands for SSH: skips the host, then lets a shell parse the remote command.
	remoteShell := filepath.Join(dir, "remote-shell")
	require.NoError(t, os.WriteFile(remoteShell, []byte("#!/bin/sh\nshift\nexec sh -c \"$*\"\n"), 0o755))
	t.Setenv("RSYNC_RSH", remoteShell)

	source := filepath.Join(dir, "episode 1.mkv")
	require.NoError(t, os.WriteFile(source, []byte("content"), 0o644))
	remoteDir := filepath.Join(dir, "Some Show (2020)", "Season 1")
	require.NoError(t, os.MkdirAll(remoteDir, 0o755))

	output, err := newRsyncCommand(t.Context(), source, "nas", remoteDir).CombinedOutput()
	require.NoError(t, err, string(output))

	uploaded, err := os.ReadFile(filepath.Join(remoteDir, "episode 1.mkv"))
	require.NoError(t, err)
	assert.Equal(t, "content", string(uploaded))
}

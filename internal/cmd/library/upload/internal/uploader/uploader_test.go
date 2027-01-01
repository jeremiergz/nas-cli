package uploader

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

func Test_GetRsyncProgress_Returns_Latest(t *testing.T) {
	tests := map[string]struct {
		output         string
		wantPercentage int
		wantSpeed      string
	}{
		"Rsync": {
			output:         "movie.mkv\n     32,768B   0%       0B/s   ??:??:??  \r  9,437,184B  45%   8.99MB/s    0:00:01  \r",
			wantPercentage: 45,
			wantSpeed:      "8.99MB/s",
		},
		"macOS": {
			output:         "movie.mkv\n       12320768  21%   11.74MB/s   00:00:03\r       24608768  41%  980.70KB/s   00:00:02\r",
			wantPercentage: 41,
			wantSpeed:      "980.70KB/s",
		},
		"incomplete line": {
			output:         "  9,437,184  45%    8.99MB/s    0:00:01\r  9,999,999  47%    9.0",
			wantPercentage: 45,
			wantSpeed:      "8.99MB/s",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			percentage, speed, err := getRsyncProgress(tt.output)
			require.NoError(t, err)
			assert.Equal(t, tt.wantPercentage, percentage)
			assert.Equal(t, tt.wantSpeed, speed)
		})
	}

	_, _, err := getRsyncProgress("sending incremental file list")
	assert.Error(t, err)
}

// newRemote returns a directory that Rsync can upload to as if it was on a remote host.
func newRemote(t *testing.T) (remoteDir string) {
	t.Helper()
	if _, err := exec.LookPath(cmdutil.CommandRsync); err != nil {
		t.Skip("rsync is not installed")
	}

	// Stands for SSH: skips the host, then lets a shell parse the remote command.
	remoteShell := filepath.Join(t.TempDir(), "remote-shell")
	require.NoError(t, os.WriteFile(remoteShell, []byte("#!/bin/sh\nshift\nexec sh -c \"$*\"\n"), 0o755))
	t.Setenv("RSYNC_RSH", remoteShell)

	remoteDir = filepath.Join(t.TempDir(), "Some Show (2020)", "Season 1")
	require.NoError(t, os.MkdirAll(remoteDir, 0o755))
	return remoteDir
}

func Test_NewRsyncCommand_Ends_With_The_Same_Content(t *testing.T) {
	content := "new version of the episode"
	tests := map[string]string{
		"no remote file":  "",
		"partial upload":  content[:10],
		"shorter version": "old version",
		"same size":       "old version of the episode",
		"longer version":  "old version of the episode, with more content",
	}
	for name, remoteContent := range tests {
		t.Run(name, func(t *testing.T) {
			remoteDir := newRemote(t)
			source := filepath.Join(t.TempDir(), "episode 1.mkv")
			require.NoError(t, os.WriteFile(source, []byte(content), 0o644))
			remoteFile := filepath.Join(remoteDir, "episode 1.mkv")
			if remoteContent != "" {
				require.NoError(t, os.WriteFile(remoteFile, []byte(remoteContent), 0o644))
				// Files that have the same size and date are not compared.
				yesterday := time.Now().Add(-24 * time.Hour)
				require.NoError(t, os.Chtimes(remoteFile, yesterday, yesterday))
			}

			output, err := newRsyncCommand(t.Context(), source, "nas", remoteDir).CombinedOutput()
			require.NoError(t, err, string(output))

			uploaded, err := os.ReadFile(remoteFile)
			require.NoError(t, err)
			assert.Equal(t, content, string(uploaded))
		})
	}
}

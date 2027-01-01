package merge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/util"
)

func Test_CheckOutputs(t *testing.T) {
	tests := map[string]struct {
		files   []string
		wantErr string
	}{
		"different names": {files: []string{"A.mkv", "B.mp4", "C.avi"}},
		"MKV and MP4":     {files: []string{"A.mkv", "B.mkv", "B.mp4"}, wantErr: "B.mkv and B.mp4 would both be saved as B.mkv"},
		"AVI and MP4":     {files: []string{"A.avi", "A.mp4"}, wantErr: "A.avi and A.mp4 would both be saved as A.mkv"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range tt.files {
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), nil, 0o600))
			}
			files, err := media.Files(dir, util.AcceptedVideoExtensions, false)
			require.NoError(t, err)

			if err := checkOutputs(files); tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.wantErr)
			}
		})
	}
}

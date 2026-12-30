package media

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Subtitles_Are_Recomputed_After_Renaming(t *testing.T) {
	dir := t.TempDir()
	touchFiles(t, dir, "Video.mkv", "Video.eng.srt", "Other.mkv")

	f, err := newFile("Video.mkv", "mkv", filepath.Join(dir, "Video.mkv"))
	require.NoError(t, err)
	assert.Len(t, f.Subtitles("eng"), 1)

	f.SetFilePath(filepath.Join(dir, "Other.mkv"))
	assert.Empty(t, f.Subtitles("eng"))
}

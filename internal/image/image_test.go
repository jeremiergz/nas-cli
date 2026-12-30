package image

import (
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ConvertToRequirements_Writes_Output_Beside_Source(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool is not installed")
	}

	dir := t.TempDir()
	subDir := filepath.Join(dir, "Season 1")
	require.NoError(t, os.MkdirAll(subDir, 0o755))

	src := filepath.Join(subDir, "Show.S01.png")
	file, err := os.Create(src)
	require.NoError(t, err)
	require.NoError(t, png.Encode(file, image.NewRGBA(image.Rect(0, 0, 10, 10))))
	require.NoError(t, file.Close())

	images := []*Image{New("Season 1/Season01", src, KindPoster)}
	require.NoError(t, ConvertToRequirements(context.Background(), images))

	assert.Equal(t, filepath.Join(subDir, "Show.S01.jpg"), images[0].FilePath)
	assert.FileExists(t, images[0].FilePath)
	assert.NoFileExists(t, src)
}

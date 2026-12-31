package image

import (
	"context"
	"image"
	"image/color"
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

// The files have four squares, which are the same colors in other WebP decoders.
func Test_DecodeWebP_Keeps_Colors_Of_Lossy_Images(t *testing.T) {
	tests := map[string]struct {
		file      string
		wantAlpha uint8
	}{
		"opaque":      {file: "lossy.webp", wantAlpha: 255},
		"transparent": {file: "lossy_alpha.webp", wantAlpha: 128},
	}
	wantColors := map[image.Point]color.NRGBA{
		image.Pt(16, 16): {R: 0, G: 0, B: 0},
		image.Pt(48, 16): {R: 255, G: 255, B: 255},
		image.Pt(16, 48): {R: 200, G: 40, B: 40},
		image.Pt(48, 48): {R: 40, G: 80, B: 200},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			file, err := os.Open(filepath.Join("testdata", tt.file))
			require.NoError(t, err)
			defer func() { _ = file.Close() }()

			decoded, err := decodeWebP(file)
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, 64, 64), decoded.Bounds())

			for point, want := range wantColors {
				got := color.NRGBAModel.Convert(decoded.At(point.X, point.Y)).(color.NRGBA)
				// Lossy compression slightly changes the colors.
				assert.InDelta(t, want.R, got.R, 3, "red at %s", point)
				assert.InDelta(t, want.G, got.G, 3, "green at %s", point)
				assert.InDelta(t, want.B, got.B, 3, "blue at %s", point)
				assert.Equal(t, tt.wantAlpha, got.A, "alpha at %s", point)
			}
		})
	}
}

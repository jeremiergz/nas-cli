package image

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

type Image struct {
	FilePath string
	Name     string
	Kind     Kind
}

// Creates a new Image instance with the given name, file path, and kind (background or poster).
func New(name, filePath string, kind Kind) *Image {
	return &Image{
		FilePath: filePath,
		Name:     name,
		Kind:     kind,
	}
}

type Kind string

const (
	DefaultDPIX int = 72
	DefaultDPIY int = 72

	KindBackground Kind = "background"
	KindPoster     Kind = "poster"

	KindBackgroundWidth  int = 3840
	KindBackgroundHeight int = 2160
	KindPosterWidth      int = 1000
	KindPosterHeight     int = 1500
)

var (
	ValidExtensions = []string{"jpg", "jpeg", "png", "webp"}
)

func (ik Kind) String() string {
	return string(ik)
}

// Scales given JPG image to specific dimensions depending on the image kind (background or poster).
func Scale(src image.Image, kind Kind) image.Image {
	var width, height int

	switch kind {
	case KindBackground:
		width = KindBackgroundWidth
		height = KindBackgroundHeight
	case KindPoster:
		width = KindPosterWidth
		height = KindPosterHeight
	}

	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	return dst
}

// Sets the DPI (Dots Per Inch) EXIF metadata of the given image file using ExifTool.
func SetDPI(ctx context.Context, inputPath string) error {
	options := []string{
		fmt.Sprintf("-XResolution=%d", DefaultDPIX),
		fmt.Sprintf("-YResolution=%d", DefaultDPIY),
		"-ResolutionUnit=inches",
		"-overwrite_original",
		inputPath,
	}

	exiftool := exec.CommandContext(ctx, cmdutil.CommandExifTool, options...)

	bufErr := new(bytes.Buffer)
	exiftool.Stderr = bufErr

	if err := exiftool.Run(); err != nil {
		return fmt.Errorf("failed to run ExifTool: %w\n%s", err, strings.TrimSpace(bufErr.String()))
	}

	return nil
}

// Converts a slice of images to meet the media server requirements.
func ConvertToRequirements(ctx context.Context, images []*Image) error {
	// Conversion is CPU-bound and each decoded image is large, so bound it by CPU count.
	eg, ctx := cmdutil.NewGroupWithContext(ctx, runtime.NumCPU())

	for _, img := range images {
		eg.Go(func() error {
			newPath, err := convertImageFileToRequirements(ctx, img.FilePath, img.Kind)
			if err != nil {
				return fmt.Errorf("failed to convert %s image file %s: %w", img.Kind, img.FilePath, err)
			}
			img.FilePath = newPath
			return nil
		})
	}

	return eg.Wait()
}

// decodeWebP decodes a WebP image with the right colors.
//
// This is a workaround for golang.org/x/image/webp (as of v0.49.0), which makes lossy images look washed out. They store
// limited range BT.601 colors, where black is 16 and white is 235, but the package returns them as if they were full
// range. If a new version fixes this, colors would be corrected twice: use [webp.Decode] directly instead.
func decodeWebP(r io.Reader) (image.Image, error) {
	decoded, err := webp.Decode(r)
	if err != nil {
		return nil, err
	}

	switch img := decoded.(type) {
	case *image.YCbCr:
		return limitedRangeToNRGBA(img, func(int, int) uint8 { return 0xff }), nil
	case *image.NYCbCrA:
		return limitedRangeToNRGBA(&img.YCbCr, func(x, y int) uint8 { return img.A[img.AOffset(x, y)] }), nil
	default:
		// Lossless images are stored as RGB.
		return decoded, nil
	}
}

func limitedRangeToNRGBA(src *image.YCbCr, alphaAt func(x, y int) uint8) *image.NRGBA {
	// The BT.601 factors are multiplied by 1<<16, to only use integers.
	const (
		luma        = 76309  // 255/219
		redFromCr   = 104597 // 1.402 * 255/224
		greenFromCb = 25675  // 0.344136 * 255/224
		greenFromCr = 53279  // 0.714136 * 255/224
		blueFromCb  = 132201 // 1.772 * 255/224
	)
	toUint8 := func(value int) uint8 {
		return uint8(min(max((value+1<<15)>>16, 0), 0xff))
	}

	dst := image.NewNRGBA(src.Rect)
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			chroma := src.COffset(x, y)
			l := (int(src.Y[src.YOffset(x, y)]) - 16) * luma
			cb := int(src.Cb[chroma]) - 128
			cr := int(src.Cr[chroma]) - 128

			pixel := dst.Pix[dst.PixOffset(x, y):][:4]
			pixel[0] = toUint8(l + cr*redFromCr)
			pixel[1] = toUint8(l - cb*greenFromCb - cr*greenFromCr)
			pixel[2] = toUint8(l + cb*blueFromCb)
			pixel[3] = alphaAt(x, y)
		}
	}
	return dst
}

// Converts the image file to meet the requirements of the media server (dimensions, format, DPI) depending on the kind
// of image (background or poster).
func convertImageFileToRequirements(ctx context.Context, src string, kind Kind) (string, error) {
	imgName := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	dir := filepath.Dir(src)
	imgExtension := strings.ToLower(strings.TrimPrefix(filepath.Ext(src), "."))

	srcFile, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("failed to open image file: %w", err)
	}
	defer func() { _ = srcFile.Close() }()

	var decoded image.Image
	shouldEncode := false
	shouldDeleteSourceFile := false

	switch imgExtension {
	case "jpg", "jpeg":
		decoded, err = jpeg.Decode(srcFile)
		if err != nil {
			return "", fmt.Errorf("failed to decode jpeg image file: %w", err)
		}
		if imgExtension == "jpeg" {
			err = os.Rename(src, filepath.Join(dir, imgName+".jpg"))
			if err != nil {
				return "", fmt.Errorf("failed to rename jpeg image file: %w", err)
			}
		}

	case "png":
		decoded, err = png.Decode(srcFile)
		if err != nil {
			return "", fmt.Errorf("failed to decode png image file: %w", err)
		}
		shouldEncode = true
		shouldDeleteSourceFile = true

	case "webp":
		decoded, err = decodeWebP(srcFile)
		if err != nil {
			return "", fmt.Errorf("failed to decode webp image file: %w", err)
		}
		shouldEncode = true
		shouldDeleteSourceFile = true

	default:
		return "", fmt.Errorf("unsupported image file format: %s", imgExtension)
	}

	// Check if the image has the desired dimensions.
	var expectedX, expectedY int
	switch kind {
	case KindBackground:
		expectedX = KindBackgroundWidth
		expectedY = KindBackgroundHeight
	case KindPoster:
		expectedX = KindPosterWidth
		expectedY = KindPosterHeight
	}
	currentX := decoded.Bounds().Dx()
	currentY := decoded.Bounds().Dy()
	if currentX != expectedX || currentY != expectedY {
		shouldEncode = true
	}

	outputFilePath := filepath.Join(dir, imgName+".jpg")

	if shouldEncode {
		decoded = Scale(decoded, kind)

		outputFile, err := os.Create(outputFilePath)
		if err != nil {
			return "", fmt.Errorf("failed to create output image file: %w", err)
		}
		defer func() { _ = outputFile.Close() }()

		err = jpeg.Encode(outputFile, decoded, &jpeg.Options{Quality: 90})
		if err != nil {
			return "", fmt.Errorf("failed to encode jpeg image file: %w", err)
		}
	}

	if shouldDeleteSourceFile {
		err = os.Remove(src)
		if err != nil {
			return "", fmt.Errorf("failed to remove original image file: %w", err)
		}
	}

	err = SetDPI(ctx, outputFilePath)
	if err != nil {
		return "", fmt.Errorf("failed to set DPI for image file: %w", err)
	}

	return outputFilePath, nil
}

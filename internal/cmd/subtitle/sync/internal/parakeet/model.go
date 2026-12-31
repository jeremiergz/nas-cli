package parakeet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/config"
)

// Model is a downloadable speech model.
type Model struct {
	URL    string
	SHA256 string
	Size   int64
}

// DefaultModel recognizes 25 European languages, including English and French.
var DefaultModel = Model{
	URL: "https://huggingface.co/ggml-org/parakeet-GGUF/resolve/35156454d1a39de06863303dd209fd2bed6ee079/" +
		"ggml-parakeet-tdt-0.6b-v3-q8_0.bin",
	SHA256: "4d64e9e96c2792186d072fde0034df0ad670cf680a2f53069052ead827fd600e",
	Size:   668_757_119,
}

// ModelPath returns the configured model, which must exist, or else where to download the default one.
func ModelPath() (path string, exists bool, err error) {
	path = viper.GetString(config.KeyParakeetModel)
	isConfigured := path != ""
	if !isConfigured {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return "", false, fmt.Errorf("could not find where to store the speech model: %w", err)
		}
		path = filepath.Join(cacheDir, "nas-cli", filepath.Base(DefaultModel.URL))
	}

	_, err = os.Stat(path)
	if err != nil && (isConfigured || !errors.Is(err, os.ErrNotExist)) {
		return "", false, fmt.Errorf("could not find speech model: %w", err)
	}
	return path, err == nil, nil
}

// Download saves the model to path once its checksum is verified.
func (m Model) Download(ctx context.Context, path string, onProgress func(received int64)) (err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return fmt.Errorf("failed to download speech model: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("failed to download speech model: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download speech model: unexpected status %s", response.Status)
	}

	if err := os.MkdirAll(filepath.Dir(path), config.DirectoryMode); err != nil {
		return fmt.Errorf("failed to create speech model directory: %w", err)
	}
	// An incomplete file must never be taken for the model.
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return fmt.Errorf("failed to create speech model file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = os.Remove(file.Name())
		}
	}()

	hash := sha256.New()
	progress := &progressWriter{onProgress: onProgress}
	if _, err := io.Copy(io.MultiWriter(file, hash, progress), response.Body); err != nil {
		return fmt.Errorf("failed to download speech model: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to save speech model: %w", err)
	}
	if sum := hex.EncodeToString(hash.Sum(nil)); sum != m.SHA256 {
		return fmt.Errorf("failed to verify speech model: checksum is %s instead of %s", sum, m.SHA256)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("failed to save speech model: %w", err)
	}
	return nil
}

type progressWriter struct {
	received   int64
	onProgress func(received int64)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.received += int64(len(p))
	w.onProgress(w.received)
	return len(p), nil
}

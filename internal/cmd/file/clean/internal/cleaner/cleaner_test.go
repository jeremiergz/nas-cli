package cleaner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/media"
)

// fakeMKVMerge creates the --output file, then exits with the given status.
func fakeMKVMerge(status string) string {
	return `#!/bin/sh
prev=""
for arg in "$@"; do
  if [ "$prev" = "--output" ]; then echo converted > "$arg"; fi
  prev="$arg"
done
echo "#GUI#error conversion message"
exit ` + status + "\n"
}

func newTestProcess(t *testing.T, script string, keepOriginal bool) (p *process, dir string) {
	t.Helper()

	binDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "mkvmerge"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	dir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Movie.avi"), []byte("original"), 0o600))
	files, err := media.Files(dir, []string{"avi"}, false)
	require.NoError(t, err)
	require.Len(t, files, 1)

	p = New(files[0], keepOriginal, false).(*process)
	p.SetTracker(&progress.Tracker{Message: "test", Total: 100})
	t.Cleanup(p.tracker.MarkAsDone)

	return p, dir
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

func Test_ConvertToMKV_Backs_Up_Original(t *testing.T) {
	p, dir := newTestProcess(t, fakeMKVMerge("0"), true)

	require.NoError(t, p.convertToMKV(t.Context()))

	assert.Equal(t, []string{"Movie.mkv", "_Movie.avi.bak"}, fileNames(t, dir))
	assert.Equal(t, filepath.Join(dir, "Movie.mkv"), p.file.FilePath())
}

func Test_ConvertToMKV_Leaves_No_Partial_File_On_Failure(t *testing.T) {
	p, dir := newTestProcess(t, fakeMKVMerge("2"), false)

	assert.ErrorContains(t, p.convertToMKV(t.Context()), "conversion message")

	assert.Equal(t, []string{"Movie.avi"}, fileNames(t, dir))
}

func Test_ConvertToMKV_Does_Not_Overwrite_Existing_File(t *testing.T) {
	p, dir := newTestProcess(t, fakeMKVMerge("0"), false)
	existingFilePath := filepath.Join(dir, "Movie.mkv")
	require.NoError(t, os.WriteFile(existingFilePath, []byte("existing"), 0o600))

	assert.ErrorContains(t, p.convertToMKV(t.Context()), "already exists")

	content, err := os.ReadFile(existingFilePath)
	require.NoError(t, err)
	assert.Equal(t, "existing", string(content))
	assert.FileExists(t, filepath.Join(dir, "Movie.avi"))
}

func Test_ConvertToMKV_Accepts_Warnings_But_Keeps_Original(t *testing.T) {
	p, dir := newTestProcess(t, fakeMKVMerge("1"), false)

	require.NoError(t, p.convertToMKV(t.Context()))

	assert.Equal(t, []string{"Movie.mkv", "_Movie.avi.bak"}, fileNames(t, dir))
	assert.NotEmpty(t, p.warnings)
}

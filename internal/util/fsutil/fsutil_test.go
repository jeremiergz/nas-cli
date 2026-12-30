package fsutil

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	}
}

func Test_List_Lists_Top_Level_Files_Only_When_Not_Recursive(t *testing.T) {
	dir := t.TempDir()
	createFiles(t, dir, "a.mkv", "b.srt", "Season 1/c.mkv")

	files, err := List(dir, []string{"mkv"}, nil, false)

	require.NoError(t, err)
	assert.Equal(t, []string{"a.mkv"}, files)
}

func Test_List_Lists_Nested_Files_With_Relative_Paths_When_Recursive(t *testing.T) {
	dir := t.TempDir()
	createFiles(t, dir, "a.mkv", "Season 1/c.mkv", "Season 1/Extras/d.mkv")

	files, err := List(dir, []string{"mkv"}, nil, true)

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"a.mkv", filepath.Join("Season 1", "c.mkv"), filepath.Join("Season 1", "Extras", "d.mkv")}, files)
}

func Test_List_Excludes_Names_Matching_Regexp(t *testing.T) {
	dir := t.TempDir()
	createFiles(t, dir, "keep.mkv", "sample.mkv")

	files, err := List(dir, []string{"mkv"}, regexp.MustCompile(`^sample`), false)

	require.NoError(t, err)
	assert.Equal(t, []string{"keep.mkv"}, files)
}

func Test_List_Reports_Unreadable_Directories(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any directory")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	createFiles(t, dir, "locked/a.mkv")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	_, err := List(dir, []string{"mkv"}, nil, true)

	assert.Error(t, err)
}

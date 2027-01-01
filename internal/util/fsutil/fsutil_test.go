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
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	_, err := List(dir, []string{"mkv"}, nil, true)

	assert.Error(t, err)
}

func Test_SetOwnerAndMode_Sets_Permissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.mkv")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	current := os.Getuid()

	require.NoError(t, SetOwnerAndMode(path, current, os.Getgid(), 0o644))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
}

func Test_SetOwnerAndMode_Reports_Missing_Files(t *testing.T) {
	err := SetOwnerAndMode(filepath.Join(t.TempDir(), "missing.mkv"), os.Getuid(), os.Getgid(), 0o644)

	assert.ErrorContains(t, err, "could not set owner of")
}

func Test_Replace_Keeps_All_Previous_Files(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.srt")
	for _, content := range []string{"first", "second", "third"} {
		newPath := filepath.Join(dir, "new")
		require.NoError(t, os.WriteFile(newPath, []byte(content), 0o600))
		require.NoError(t, Replace(path, newPath))
	}

	for name, want := range map[string]string{"a.srt": "third", "_a.srt.bak": "first", "_a.srt.2.bak": "second"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, want, string(content))
	}
}

func Test_Replace_Restores_File_On_Failure(t *testing.T) {
	dir := t.TempDir()
	createFiles(t, dir, "a.srt")

	assert.Error(t, Replace(filepath.Join(dir, "a.srt"), filepath.Join(dir, "missing")))
	assert.FileExists(t, filepath.Join(dir, "a.srt"))
	assert.NoFileExists(t, filepath.Join(dir, "_a.srt.bak"))
}

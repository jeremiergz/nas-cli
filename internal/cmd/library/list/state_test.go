package list

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Reads a local directory the way the SFTP client reads a remote one.
func readLocalDir(path string) ([]fs.FileInfo, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	infos := make([]fs.FileInfo, len(entries))
	for i, entry := range entries {
		if infos[i], err = entry.Info(); err != nil {
			return nil, err
		}
	}
	return infos, nil
}

func createFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, nil, 0o600))
	}
}

func Test_Movie_LoadFiles_Computes_State(t *testing.T) {
	tests := map[string]struct {
		files []string
		want  state
	}{
		"complete":                {files: []string{"m.mkv", "poster.jpg", "background.jpg"}, want: stateComplete},
		"partial":                 {files: []string{"m.mkv", "poster.jpg"}, want: statePartial},
		"incomplete":              {files: []string{"m.MKV"}, want: stateIncomplete},
		"file without extension":  {files: []string{"m.mkv", "README"}, want: stateIncomplete},
		"no video, no extensions": {files: []string{"README", "trailing."}, want: stateUnknown},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			createFiles(t, filepath.Join(dir, "Movie"), tt.files...)

			m := &movie{readDir: readLocalDir, RemoteDir: dir, Name: "Movie"}
			require.NoError(t, m.loadFiles(t.Context()))

			assert.Equal(t, tt.want, m.State)
			assert.Len(t, m.Files, len(tt.files))
		})
	}
}

func Test_Show_LoadSeasons_Computes_State(t *testing.T) {
	images := []string{"poster.jpg", "background.jpg"}
	tests := map[string]struct {
		files []string
		want  state
	}{
		"complete": {
			files: append([]string{"Season 0/e.mkv", "Season 0/season-specials-poster.jpg", "Season 1/e.mkv", "Season 1/Season01.jpg"}, images...),
			want:  stateComplete,
		},
		"poster of another season": {
			files: append([]string{"Season 1/e.mkv", "Season 1/Season02.jpg"}, images...),
			want:  statePartial,
		},
		"season image next to seasons": {
			files: append([]string{"Season01.jpg", "Season 1/e.mkv", "Season 1/Season01.jpg"}, images...),
			want:  stateComplete,
		},
		"incomplete": {files: []string{"Season 1/e.mkv"}, want: stateIncomplete},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			createFiles(t, filepath.Join(dir, "Show"), tt.files...)

			s := &show{readDir: readLocalDir, RemoteDir: dir, Name: "Show"}
			require.NoError(t, s.loadSeasons(t.Context()))

			assert.Equal(t, tt.want, s.State)
		})
	}
}

func Test_Print_Shows_Items_Under_Their_Folder(t *testing.T) {
	out := new(strings.Builder)
	printMovies(out, map[string][]*movie{
		"/c": {{Name: "Alien", State: statePartial}},
		"/a": {{Name: "b", State: stateComplete}, {Name: "A", State: stateComplete}},
		"/b": {},
	})
	assert.Regexp(t, `(?s)/a  2 movies\n.*A      complete\n.*b      complete\n.*/b  0 movies\n.*/c  1 movie\n.*Alien  partial`,
		pterm.RemoveColorFromString(out.String()))

	out.Reset()
	printShows(out, map[string][]*show{
		"/b": {{Name: "Dark", State: stateComplete}},
		"/a": {{Name: "Lost", State: stateComplete}},
	})
	assert.Regexp(t, `(?s)/a  1 show\n.*Lost  complete\n.*/b  1 show\n.*Dark  complete`,
		pterm.RemoveColorFromString(out.String()))
}

func Test_Show_LoadSeasons_Sorts_Seasons_By_Number(t *testing.T) {
	dir := t.TempDir()
	createFiles(t, filepath.Join(dir, "Show"), "Season 10/e.mkv", "Season 2/e.mkv", "Season 1/e.mkv")

	s := &show{readDir: readLocalDir, RemoteDir: dir, Name: "Show"}
	require.NoError(t, s.loadSeasons(t.Context()))

	names := make([]string, len(s.Seasons))
	for i, season := range s.Seasons {
		names[i] = season.Name
	}
	assert.Equal(t, []string{"Season 1", "Season 2", "Season 10"}, names)
}

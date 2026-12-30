package media

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func touchFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644))
	}
}

func Test_ListMovies_Finds_Images_Next_To_Recursive_Movies(t *testing.T) {
	wd := t.TempDir()
	touchFiles(t, filepath.Join(wd, "Movie (2001)"), "Movie (2001).mkv", "Movie (2001).poster.jpg")

	movies, err := ListMovies(wd, []string{"mkv"}, true)

	require.NoError(t, err)
	require.Len(t, movies, 1)
	require.Len(t, movies[0].Images(), 1)
	assert.Equal(t, filepath.Join(wd, "Movie (2001)", "Movie (2001).poster.jpg"), movies[0].Images()[0].FilePath)
}

func Test_ListShows_Does_Not_Assign_Images_Of_Similar_Names(t *testing.T) {
	wd := t.TempDir()
	touchFiles(t, wd,
		"Dune - S01E01.mkv",
		"Dune Prophecy - S01E01.mkv",
		"Dune Prophecy.S01.jpg",
		"Dune Prophecy.poster.jpg",
		"Dune.poster.jpg",
	)

	shows, err := ListShows(wd, []string{"mkv"}, false)

	require.NoError(t, err)
	require.Len(t, shows, 2)
	for _, show := range shows {
		switch show.Name() {
		case "Dune":
			require.Len(t, show.Images(), 1)
			assert.Equal(t, filepath.Join(wd, "Dune.poster.jpg"), show.Images()[0].FilePath)
		case "Dune Prophecy":
			require.Len(t, show.Images(), 2)
		default:
			t.Fatalf("unexpected show %q", show.Name())
		}
	}
}

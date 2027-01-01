package format

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd"
	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_Format_Never_Overwrites_Files(t *testing.T) {
	tests := map[string]struct {
		kind    string
		files   []string
		wantErr string
	}{
		"movies with the same name": {
			kind:    "movies",
			files:   []string{"Another.Movie.2000.mkv", "Some.Movie.1999.720p.mkv", "Some.Movie.1999.mkv"},
			wantErr: "would have the same name: Some Movie (1999).mkv",
		},
		"existing movie": {
			kind:    "movies",
			files:   []string{"Some Movie (1999).mkv", "Some.Movie.1999.mkv"},
			wantErr: "Some Movie (1999).mkv",
		},
		"movie without year": {
			kind:    "movies",
			files:   []string{"Another.Movie.2000.mkv", "Some.Movie.mkv"},
			wantErr: "could not find the year of Some.Movie.mkv",
		},
		"episodes with the same name": {
			kind:    "shows",
			files:   []string{"some.show.s01e01.720p.mkv", "some.show.s01e01.mkv", "some.show.s01e02.mkv"},
			wantErr: "would have the same name: Some Show - S01E01.mkv",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pterm.SetDefaultOutput(io.Discard)
			dir := t.TempDir()
			config.Dir = t.TempDir()
			for _, file := range tt.files {
				// The name as content tells which file is which.
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(file), 0o600))
			}

			rootCmd := cmd.New()
			rootCmd.AddCommand(New())
			rootCmd.SetOut(io.Discard)
			rootCmd.SetErr(io.Discard)
			rootCmd.SetArgs([]string{"format", tt.kind, "--yes", dir})
			require.ErrorContains(t, rootCmd.ExecuteContext(t.Context()), tt.wantErr)

			for _, file := range tt.files {
				content, err := os.ReadFile(filepath.Join(dir, file))
				require.NoError(t, err)
				assert.Equal(t, file, string(content))
			}
		})
	}
}

func Test_Rename(t *testing.T) {
	pterm.SetDefaultOutput(io.Discard)
	dir := t.TempDir()
	prepareMovies(t, dir, []string{"a.mkv", "b.mkv", "movie.mkv", "existing.mkv"})

	err := rename(dir, []renaming{{"a.mkv", "new.mkv"}, {"b.mkv", "existing.mkv"}}, os.Getuid(), os.Getgid())
	assert.ErrorContains(t, err, "b.mkv cannot be renamed: existing.mkv already exists")
	assert.FileExists(t, filepath.Join(dir, "a.mkv"))

	// Files can keep their name, or only change its case.
	require.NoError(t, rename(dir, []renaming{{"a.mkv", "a.mkv"}, {"movie.mkv", "Movie.mkv"}}, os.Getuid(), os.Getgid()))
	names, err := filepath.Glob(filepath.Join(dir, "*ovie.mkv"))
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, "Movie.mkv")}, names)
}

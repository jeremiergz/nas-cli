package upload

import (
	"strings"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/media"
)

const zpoolList = "NAME        SIZE  ALLOC   FREE  CKPOINT  EXPANDSZ   FRAG    CAP  DEDUP    HEALTH  ALTROOT\r\n" +
	"tank       21.8T  15.2T  6.60T        -         -     3%    69%  1.00x    ONLINE  -\r\n" +
	"tank-2     10.9T  1.09T  9.81T        -         -     0%    10%  1.00x    ONLINE  -\r\n"

func Test_GetDiskUsage(t *testing.T) {
	pools, err := parsePoolsUsage(zpoolList)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"tank": 69, "tank-2": 10}, pools)

	tests := map[string]int{
		"/tank/media/movies":       69,
		"/mnt/tank-2/media/movies": 10,
		"/volumes/tank-2-mount/tv": 10,
		"/volumes/mytank/tv":       69,
	}
	for path, want := range tests {
		usage, err := getDiskUsage(pools, path)
		assert.NoError(t, err)
		assert.Equal(t, want, usage, path)
	}

	_, err = getDiskUsage(pools, "/other/media")
	assert.ErrorContains(t, err, "/other/media")
}

func Test_ToShortName(t *testing.T) {
	assert.Equal(t, "Movie (2001)", toShortName("/tank/movies/Movie (2001)", 1))
	assert.Equal(t, "Show/Season 1", toShortName("/tank/tvshows/Show/Season 1", 2))
}

func Test_SortBy_Set(t *testing.T) {
	tests := map[string]SortBy{"year": SortByYear, "Y": SortByYear, "NAME": SortByName, "n": SortByName}
	for value, want := range tests {
		var sortBy SortBy
		assert.NoError(t, sortBy.Set(value))
		assert.Equal(t, want, sortBy)
	}

	var sortBy SortBy
	assert.ErrorContains(t, sortBy.Set("size"), "must be one of")
}

func Test_Subcommands_Accept_A_Directory(t *testing.T) {
	cmd := New()
	for _, name := range []string{"animes", "movies", "tvshows"} {
		subCmd, args, err := cmd.Find([]string{name, "directory"})
		require.NoError(t, err)
		assert.NoError(t, subCmd.ValidateArgs(args), name)
		assert.Error(t, subCmd.ValidateArgs([]string{"first", "second"}), name)
	}
}

type namedFile struct {
	media.MediaFile
	name string
}

func (f namedFile) Basename() string { return f.name }

func Test_PrintUploads_Aligns_Destinations(t *testing.T) {
	out := new(strings.Builder)
	printUploads(out, map[string][]*upload{"/tv/Show/Season 1": {
		{File: namedFile{name: "Show - S01E01.mkv"}},
		{File: namedFile{name: "Show - S01E100.mkv"}},
	}}, media.KindTVShow)

	assert.Equal(t, "── \uf26c  Show/Season 1  2 episodes\n"+
		"   ├─ \uf1c8  Show - S01E01.mkv   →  /tv/Show/Season 1/\n"+
		"   └─ \uf1c8  Show - S01E100.mkv  →  /tv/Show/Season 1/\n",
		pterm.RemoveColorFromString(out.String()))
}

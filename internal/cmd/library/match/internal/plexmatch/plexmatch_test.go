package plexmatch

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"

	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_ParseMatchingFile_Returns_Sorted_IDs(t *testing.T) {
	ids := parseMatchingFile("tvdbid: 81189\nimdbid: tt0903747\n# comment\ntmdbid: 1396\n")

	assert.Equal(t, []*ID{
		{Identifier: "imdb", Value: "tt0903747"},
		{Identifier: "tmdb", Value: "1396"},
		{Identifier: "tvdb", Value: "81189"},
	}, ids)
	assert.Empty(t, parseMatchingFile(""))
}

func Test_GetShowsDetails_Names_The_Missing_Configuration_Key(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)

	_, err := GetShowsDetails(t.Context(), ShowsKindAnime)
	assert.ErrorContains(t, err, config.KeySCPDestAnimesPaths)

	_, err = GetShowsDetails(t.Context(), ShowsKindTVShow)
	assert.ErrorContains(t, err, config.KeySCPDestTVShowsPaths)
}

func Test_SortShows_Ignores_Case(t *testing.T) {
	shows := []*Show{{Name: "beta"}, {Name: "Gamma"}, {Name: "Alpha"}}

	SortShows(shows)

	assert.Equal(t, []*Show{{Name: "Alpha"}, {Name: "beta"}, {Name: "Gamma"}}, shows)
}

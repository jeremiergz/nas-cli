package plexmatch

import (
	"encoding/json"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func Test_NewShow(t *testing.T) {
	tests := map[string]struct {
		metadata string
		wantErr  string
	}{
		"valid":             {metadata: `{"Guid": [{"id": "tvdb://2"}, {"id": "IMDB://tt1"}], "Location": [{"path": "/tv/Some Show"}]}`},
		"no metadata":       {wantErr: "no Plex metadata"},
		"no ID":             {metadata: `{"Location": [{"path": "/tv/Some Show"}]}`, wantErr: "no ID in Plex"},
		"unusual ID":        {metadata: `{"Guid": "unusual", "Location": [{"path": "/tv/Some Show"}]}`, wantErr: `unknown ID format "unusual"`},
		"several locations": {metadata: `{"Guid": "tvdb://2", "Location": [{"path": "/a"}, {"path": "/b"}]}`, wantErr: "got 2"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var response apiMetadataResponse
			require.NoError(t, json.Unmarshal([]byte(`{"MediaContainer": {"Metadata": [`+tt.metadata+`]}}`), &response))

			show, err := NewShow("Some Show", &response)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, &Show{
				Name:       "Some Show",
				FolderName: "Some Show",
				IDs:        []*ID{{Identifier: "imdb", Value: "tt1"}, {Identifier: "tvdb", Value: "2"}},
			}, show)
		})
	}
}

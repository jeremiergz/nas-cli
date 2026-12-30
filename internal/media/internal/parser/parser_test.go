package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Parse_Reads_Flags_And_Fields(t *testing.T) {
	file, err := Parse("Avatar.2009.3D.1080p.BluRay.mkv")

	assert.NoError(t, err)
	assert.Equal(t, "Avatar", file.Title)
	assert.Equal(t, 2009, file.Year)
	assert.Equal(t, "1080p", file.Resolution)
	assert.Equal(t, "mkv", file.Container)
	assert.True(t, file.ThreeD)
}

func Test_Parse_Reads_Season_And_Episode(t *testing.T) {
	file, err := Parse("Show Name - S02E05 - Title.mkv")

	assert.NoError(t, err)
	assert.Equal(t, 2, file.Season)
	assert.Equal(t, 5, file.Episode)
}

package extractor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_OutputFilenames_Are_Unique(t *testing.T) {
	streams := []SubtitleStream{
		{Lang: "fre", Forced: true},
		{Lang: "fre"},
		{Lang: "eng"},
		{Lang: "eng", Title: "SDH"},
		{Lang: "fre", Forced: true},
		{Lang: "eng", Title: "Commentary"},
	}
	assert.Equal(t, []string{
		"Movie.fre.forced.srt",
		"Movie.fre.srt",
		"Movie.eng.srt",
		"Movie.eng.2.srt",
		"Movie.fre.forced.2.srt",
		"Movie.eng.3.srt",
	}, OutputFilenames("Movie.mkv", streams))
}

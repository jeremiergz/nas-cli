package sync

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const probedStreams = `[
	{"index": 0, "codec_type": "video", "codec_name": "hevc", "disposition": {"default": 1}},
	{"index": 1, "codec_type": "audio", "codec_name": "dts", "channel_layout": "5.1(side)", "tags": {"language": "fra", "title": "VFF"}, "disposition": {"default": 1}},
	{"index": 2, "codec_type": "audio", "codec_name": "ac3", "channel_layout": "stereo", "tags": {"LANGUAGE": "eng"}, "disposition": {"original": 1}},
	{"index": 3, "codec_type": "audio", "codec_name": "ac3", "tags": {"language": "spa"}},
	{"index": 4, "codec_type": "audio", "codec_name": "ac3", "tags": {"language": "und"}},
	{"index": 5, "codec_type": "subtitle", "codec_name": "hdmv_pgs_subtitle", "tags": {"language": "eng"}},
	{"index": 6, "codec_type": "subtitle", "codec_name": "subrip", "tags": {"language_ietf": "fr-CA"}, "disposition": {"forced": 1}}
]`

func testReferences(t *testing.T) []reference {
	t.Helper()
	var streams []probedStream
	require.NoError(t, json.Unmarshal([]byte(probedStreams), &streams))
	return streamReferences(streams, false)
}

func labelsOf(references []reference) []string {
	labels := make([]string, len(references))
	for i, r := range references {
		labels[i] = r.label
	}
	return labels
}

func Test_StreamReferences_Lists_Usable_Streams(t *testing.T) {
	references := testReferences(t)

	// Like in video players, unsupported streams are also counted.
	assert.Equal(t, []string{
		"Audio #1 - French - dts 5.1(side) - VFF - default",
		"Audio #2 - English - ac3 stereo - original",
		"Audio #4 - Unknown language - ac3",
		"Subtitles #2 - French - subrip - forced",
	}, labelsOf(references))
	assert.Equal(t, reference{
		kind:     referenceKindSubtitle,
		language: "fre",
		stream:   6,
		label:    "Subtitles #2 - French - subrip - forced",
	}, references[3])
}

func Test_StreamReferences_Keeps_Unsupported_Languages_On_Demand(t *testing.T) {
	streams := []probedStream{{CodecType: "audio", CodecName: "ac3", Tags: map[string]string{"language": "spa"}}}

	assert.Empty(t, streamReferences(streams, false))
	assert.Equal(t, []string{"Audio #1 - Spanish - ac3"}, labelsOf(streamReferences(streams, true)))
}

func Test_FilterReferences(t *testing.T) {
	references := testReferences(t)

	assert.Len(t, filterReferences(references, "", ""), 4)
	assert.Len(t, filterReferences(references, referenceKindAudio, ""), 3)
	assert.Len(t, filterReferences(references, referenceKindSubtitle, ""), 1)
	assert.Len(t, filterReferences(references, "", "fre"), 2)
	assert.Empty(t, filterReferences(references, referenceKindSubtitle, "eng"))
	assert.Len(t, references, 4, "the original list must not change")
}

func Test_DefaultReference_Prefers_Original_Audio(t *testing.T) {
	references := testReferences(t)

	assert.Equal(t, 2, defaultReference(references).stream)

	references[1].isOriginal = false
	assert.Equal(t, 1, defaultReference(references).stream, "or else the default audio")

	references[0].isDefault = false
	assert.Equal(t, 1, defaultReference(references).stream, "or else any audio")

	assert.Equal(t, 6, defaultReference(references[3:]).stream, "or else subtitles")
}

func Test_NormalizeLanguage(t *testing.T) {
	tests := map[string]string{
		"eng": "eng", "en": "eng", "en-US": "eng",
		"fre": "fre", "fra": "fre", "fr": "fre", "FR-ca": "fre",
		"spa": "spa", "und": "und", "": "", "?": "?",
	}
	for code, want := range tests {
		assert.Equal(t, want, normalizeLanguage(code), code)
	}
}

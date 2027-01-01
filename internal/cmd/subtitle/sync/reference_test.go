package sync

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Labels are compared without their colors.
func TestMain(m *testing.M) {
	pterm.DisableColor()
	os.Exit(m.Run())
}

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
		"\uf028  Audio #1       🇫🇷 French    dts 5.1(side) · VFF · default",
		"\uf028  Audio #2       🇺🇸 English   ac3 stereo · original",
		"\uf028  Audio #4          Unknown   ac3",
		"\uf20a  Subtitles #2   🇫🇷 French    subrip · forced",
	}, labelsOf(references))
	assert.Equal(t, reference{
		kind:     referenceKindSubtitle,
		language: "fre",
		stream:   6,
		label:    "\uf20a  Subtitles #2   🇫🇷 French    subrip · forced",
		isForced: true,
	}, references[3])
}

func Test_StreamReferences_Keeps_Unsupported_Languages_On_Demand(t *testing.T) {
	streams := []probedStream{{CodecType: "audio", CodecName: "ac3", Tags: map[string]string{"language": "spa"}}}

	assert.Empty(t, streamReferences(streams, false))
	assert.Equal(t, []string{"\uf028  Audio #1       🇪🇸 Spanish   ac3"}, labelsOf(streamReferences(streams, true)))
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

func Test_IsForcedTitle(t *testing.T) {
	for _, title := range []string{"Forced", "FR Forced", "Français (forcés)", "FORCÉ"} {
		assert.True(t, isForcedTitle(title), title)
	}
	for _, title := range []string{"", "Full", "SDH", "Français complets"} {
		assert.False(t, isForcedTitle(title), title)
	}
}

func Test_DefaultReference(t *testing.T) {
	const eng, fre = "eng", "fre"
	audio := func(language string) reference { return reference{kind: referenceKindAudio, language: language} }
	embedded := func(language string) reference {
		return reference{kind: referenceKindSubtitle, language: language}
	}
	synchronized := func(language string) reference {
		return reference{kind: referenceKindSynchronizedFile, language: language, isOnTime: true}
	}
	original, byDefault, forced := audio(eng), audio(eng), embedded(fre)
	original.isOriginal, byDefault.isDefault, forced.isForced = true, true, true
	originalFrench := audio(fre)
	originalFrench.isOriginal, originalFrench.isDefault = true, true
	file := reference{kind: referenceKindSubtitleFile, language: fre}
	fileOnTime := file
	fileOnTime.isOnTime = true

	full, forcedJob := syncJob{language: fre}, syncJob{language: fre, forced: true}
	tests := map[string]struct {
		job        syncJob
		references []reference
		// Index of the reference, or -1.
		want int
	}{
		"English audio":                   {full, []reference{originalFrench, embedded(fre), audio(eng)}, 2},
		"original English audio":          {full, []reference{audio(eng), byDefault, original}, 2},
		"default English audio":           {full, []reference{audio(eng), byDefault}, 1},
		"French audio":                    {full, []reference{embedded(eng), audio(""), audio(fre)}, 2},
		"any audio":                       {full, []reference{embedded(eng), audio("")}, 1},
		"embedded subtitles":              {full, []reference{file, embedded(eng)}, 1},
		"files that may not be on time":   {full, []reference{file}, -1},
		"nothing":                         {full, nil, -1},
		"forced, synchronized":            {forcedJob, []reference{audio(eng), embedded(fre), synchronized(eng), synchronized(fre)}, 3},
		"forced, file on time":            {forcedJob, []reference{audio(eng), embedded(fre), fileOnTime}, 2},
		"forced, embedded":                {forcedJob, []reference{audio(eng), embedded(eng), forced, embedded(fre), file}, 3},
		"forced, nothing in its language": {forcedJob, []reference{audio(fre), audio(eng), embedded(eng), forced, synchronized(eng)}, 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := defaultReference(tt.job, tt.references)

			require.Equal(t, tt.want >= 0, ok)
			if ok {
				assert.Equal(t, tt.references[tt.want], got)
			}
		})
	}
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

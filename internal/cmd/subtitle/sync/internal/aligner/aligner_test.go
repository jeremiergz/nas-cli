package aligner

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dialogue returns random subtitles in English, along with their French translation.
func dialogue(t *testing.T, seed uint64, count int) (english, french Track) {
	t.Helper()
	all, err := dictionaries()
	require.NoError(t, err)
	fromEnglish := all[English].byWord
	// Few enough words for some to be repeated, as in real dialogues.
	vocabulary := slices.Sorted(maps.Keys(fromEnglish))
	random := rand.New(rand.NewPCG(seed, 0))
	random.Shuffle(len(vocabulary), func(i, j int) { vocabulary[i], vocabulary[j] = vocabulary[j], vocabulary[i] })
	vocabulary = vocabulary[:500]

	english, french = Track{Language: English}, Track{Language: French}
	at := time.Minute
	for range count {
		at += time.Duration(500+random.IntN(12_000)) * time.Millisecond
		end := at + time.Duration(1500+random.IntN(2500))*time.Millisecond

		var words, translations []string
		for range 4 {
			word := vocabulary[random.IntN(len(vocabulary))]
			words = append(words, word)
			translations = append(translations, fromEnglish[word][0])
		}
		english.Texts = append(english.Texts, Text{Start: at, End: end, Text: strings.Join(words, " ")})
		french.Texts = append(french.Texts, Text{Start: at, End: end, Text: strings.Join(translations, " ")})
		at = end
	}
	return english, french
}

func desynchronize(track Track, ratio float64, offset time.Duration) Track {
	change := Alignment{Ratio: ratio, Offset: offset}
	track.Texts = slices.Clone(track.Texts)
	for i := range track.Texts {
		track.Texts[i].Start = change.Convert(track.Texts[i].Start)
		track.Texts[i].End = change.Convert(track.Texts[i].End)
	}
	return track
}

func assertAligned(t *testing.T, want Track, subtitles Track, alignment Alignment) {
	t.Helper()
	for _, i := range []int{0, len(want.Texts) / 2, len(want.Texts) - 1} {
		got := alignment.Convert(subtitles.Texts[i].Start)
		assert.InDelta(t, want.Texts[i].Start.Seconds(), got.Seconds(), 0.3, "text %d", i)
	}
}

func Test_Align_Finds_Alignment(t *testing.T) {
	english, french := dialogue(t, 1, 600)
	unknown := french
	unknown.Language = ""

	languages := map[string]struct{ subtitles, reference Track }{
		"same language":              {subtitles: english, reference: english},
		"English to French":          {subtitles: english, reference: french},
		"French to English":          {subtitles: french, reference: english},
		"English to unknown":         {subtitles: english, reference: unknown},
		"French to unknown language": {subtitles: french, reference: unknown},
	}
	changes := map[string]struct {
		ratio  float64
		offset time.Duration
	}{
		"on time":           {ratio: 1},
		"late":              {ratio: 1, offset: 42 * time.Second},
		"early":             {ratio: 1, offset: -55 * time.Second},
		"25 to 23.976 fps":  {ratio: 25 / 23.976, offset: 3 * time.Second},
		"24 to 25 fps":      {ratio: 24.0 / 25, offset: -8 * time.Second},
		"24 to 23.976 fps":  {ratio: 24 / 23.976, offset: time.Second},
		"minutes of offset": {ratio: 1, offset: 8 * time.Minute},
	}

	for language, tracks := range languages {
		for change, c := range changes {
			t.Run(language+" "+change, func(t *testing.T) {
				t.Parallel()
				subtitles := desynchronize(tracks.subtitles, c.ratio, c.offset)

				alignment, err := Align(subtitles, tracks.reference)

				require.NoError(t, err)
				assertAligned(t, tracks.reference, subtitles, alignment)
				assert.Greater(t, alignment.Matches, 300)
			})
		}
	}
}

func Test_Align_Works_With_Little_Dialogue(t *testing.T) {
	english, french := dialogue(t, 2, 30)
	subtitles := desynchronize(french, 1, 20*time.Second)

	alignment, err := Align(subtitles, english)

	require.NoError(t, err)
	assertAligned(t, english, subtitles, alignment)
}

func Test_Align_Works_With_Samples(t *testing.T) {
	english, french := dialogue(t, 7, 600)
	subtitles := desynchronize(french, 25/23.976, 20*time.Second)
	reference := Track{Language: English}
	for start := 2 * time.Minute; start < 90*time.Minute; start += 5 * time.Minute {
		reference.Parts = append(reference.Parts, Part{Start: start, End: start + 30*time.Second})
	}
	for _, text := range english.Texts {
		if slices.ContainsFunc(reference.Parts, func(p Part) bool { return text.Start >= p.Start && text.End <= p.End }) {
			reference.Texts = append(reference.Texts, text)
		}
	}
	require.Less(t, len(reference.Texts), 100)

	alignment, err := Align(subtitles, reference)

	require.NoError(t, err)
	assertAligned(t, english, subtitles, alignment)
}

// Subtitles outlast speech, which must not make them appear early.
func Test_Align_Shows_Subtitles_When_Speech_Starts(t *testing.T) {
	english, french := dialogue(t, 8, 600)
	speech := Track{Language: English}
	for _, text := range english.Texts {
		at := text.Start
		for word := range strings.FieldsSeq(text.Text) {
			speech.Texts = append(speech.Texts, Text{Start: at, End: at + 250*time.Millisecond, Text: word})
			at += 250 * time.Millisecond
		}
	}

	for _, track := range []Track{english, french} {
		t.Run(track.Language, func(t *testing.T) {
			subtitles := desynchronize(track, 1, 20*time.Second)

			alignment, err := Align(subtitles, speech)

			require.NoError(t, err)
			for _, i := range []int{0, 300, 599} {
				got := alignment.Convert(subtitles.Texts[i].Start)
				assert.InDelta(t, english.Texts[i].Start.Seconds(), got.Seconds(), 0.05, "text %d", i)
			}
		})
	}
}

// Ads are often added long after the end.
func Test_Align_Ignores_Isolated_Subtitles(t *testing.T) {
	english, _ := dialogue(t, 1, 130)
	subtitles := desynchronize(english, 1, 20*time.Second)
	subtitles.Texts = append(subtitles.Texts, Text{Start: 9 * time.Hour, End: 9*time.Hour + time.Second, Text: "Visit us"})

	alignment, err := Align(subtitles, english)

	require.NoError(t, err)
	assertAligned(t, english, subtitles, alignment)
}

// Over a few minutes, 23.976 and 24 fps match nearly as well, so mistakes can only be made rare.
func Test_Align_Rarely_Changes_Speed_Of_Short_Videos(t *testing.T) {
	mistakes := 0
	for seed := range uint64(5) {
		english, _ := dialogue(t, seed, 30)
		random := rand.New(rand.NewPCG(seed, 1))
		speech := Track{Language: English}
		for _, text := range english.Texts {
			at := text.Start
			for word := range strings.FieldsSeq(text.Text) {
				end := at + time.Duration(150+random.IntN(400))*time.Millisecond
				speech.Texts = append(speech.Texts, Text{Start: at, End: end, Text: word})
				at = end
			}
		}

		alignment, err := Align(desynchronize(english, 1, 20*time.Second), speech)

		require.NoError(t, err)
		if alignment.Ratio != 1 {
			mistakes++
		}
	}
	assert.LessOrEqual(t, mistakes, 1)
}

func Test_StartsAfterPause(t *testing.T) {
	track := Track{
		Texts: []Text{
			{Start: 2 * time.Second, End: 3 * time.Second},
			{Start: 3200 * time.Millisecond, End: 4 * time.Second},
			{Start: 5 * time.Second, End: 6 * time.Second},
			// Speech may have started before this part.
			{Start: 60100 * time.Millisecond, End: 61 * time.Second},
			{Start: 62 * time.Second, End: 63 * time.Second},
		},
		Parts: []Part{{End: 30 * time.Second}, {Start: 60 * time.Second, End: 90 * time.Second}},
	}

	assert.Equal(t, []time.Duration{2 * time.Second, 5 * time.Second, 62 * time.Second}, startsAfterPause(track))
	assert.Empty(t, startsAfterPause(Track{}))
}

func Test_SpeechMatcher_Ignores_Unknown_Parts(t *testing.T) {
	reference := Track{
		Texts: []Text{{Start: 10 * time.Second, End: 15 * time.Second}},
		Parts: []Part{{Start: 10 * time.Second, End: 20 * time.Second}, {Start: 100 * time.Second, End: 110 * time.Second}},
	}

	cumulated := newSpeechMatcher(Track{}, reference).cumulated

	at := func(t float64) float64 { return cumulated[int(t/step)] }
	assert.Zero(t, at(9))
	assert.Greater(t, at(15), at(11))
	assert.Less(t, at(19), at(15))
	assert.InDelta(t, at(30), at(90), 0.001)
	assert.Less(t, at(109), at(101))
}

func Test_Align_Works_Without_Common_Words(t *testing.T) {
	reference, _ := dialogue(t, 3, 600)
	subtitles := desynchronize(reference, 1, 20*time.Second)
	for i := range subtitles.Texts {
		subtitles.Texts[i].Text = "???"
	}

	alignment, err := Align(subtitles, reference)

	require.NoError(t, err)
	assertAligned(t, reference, subtitles, alignment)
	assert.Zero(t, alignment.Matches)
}

func Test_Align_Rejects(t *testing.T) {
	english, french := dialogue(t, 4, 600)
	otherEnglish, otherFrench := dialogue(t, 5, 600)
	few, _ := dialogue(t, 6, 1)

	tests := map[string]struct{ subtitles, reference Track }{
		"another video":                     {subtitles: otherEnglish, reference: english},
		"another video in another language": {subtitles: otherFrench, reference: english},
		"another translated video":          {subtitles: otherEnglish, reference: french},
		"too few texts":                     {subtitles: few, reference: few},
		"no subtitles":                      {reference: english},
		"no reference":                      {subtitles: english},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := Align(tt.subtitles, tt.reference)

			assert.ErrorIs(t, err, ErrUncertain)
		})
	}
}

func Test_SplitWords_Normalizes_Text(t *testing.T) {
	assert.Equal(t, []string{"l", "oeuvre", "deja", "vue", "en", "1963"}, splitWords("L'œuvre, DÉJÀ-vue en 1963 !"))
}

func Test_Stem_Ignores_Endings_And_Short_Words(t *testing.T) {
	assert.Equal(t, stem("believed"), stem("believes"))
	assert.Equal(t, "1963", stem("1963"))
	assert.Empty(t, stem("the"))
}

func Test_Dictionaries_Translate_Both_Ways(t *testing.T) {
	all, err := dictionaries()

	require.NoError(t, err)
	assert.Contains(t, all[English].translate("money"), stem("argent"))
	assert.Contains(t, all[French].translate("argent"), stem("money"))
	assert.Contains(t, all[English].translate("believing"), stem("croire"), "inflected words use the entries of similar ones")

	// Subtitles are compared without accents or ligatures.
	assert.Contains(t, all[English].translate("truth"), stem(normalize("vérité")))
	assert.Contains(t, all[French].translate(normalize("vérité")), stem("truth"))
	assert.Contains(t, all[English].translate("sister"), stem(normalize("sœur")))
}

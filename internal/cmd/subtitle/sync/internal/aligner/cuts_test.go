package aligner

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addScene delays texts from the given one, as if a scene was added before it.
func addScene(track Track, first int, duration time.Duration) Track {
	track.Texts = slices.Clone(track.Texts)
	for i := first; i < len(track.Texts); i++ {
		track.Texts[i].Start += duration
		track.Texts[i].End += duration
	}
	return track
}

func Test_FindCuts(t *testing.T) {
	english, french := dialogue(t, 1, 150)
	type scene struct {
		first    int
		duration time.Duration
	}
	tests := map[string][]scene{
		"no cut": nil,
		// Over a short video, it looks like another speed.
		"short scene":    {{first: 75, duration: 2 * time.Second}},
		"long scene":     {{first: 15, duration: time.Minute}},
		"removed scene":  {{first: 100, duration: -400 * time.Millisecond}, {first: 101, duration: -2 * time.Second}},
		"several scenes": {{first: 40, duration: 3 * time.Second}, {first: 80, duration: 3 * time.Second}},
	}
	for name, scenes := range tests {
		for _, subtitles := range []Track{english, french} {
			t.Run(name+" "+subtitles.Language, func(t *testing.T) {
				reference := english
				for _, s := range scenes {
					reference = addScene(reference, s.first, s.duration)
				}
				subtitles := desynchronize(subtitles, 1, 20*time.Second)
				alignment, _ := Align(subtitles, reference)

				cuts, err := FindCuts(subtitles, reference, alignment)

				require.NoError(t, err)
				if name == "removed scene" {
					// Both are too close to be told apart.
					scenes = []scene{{first: 100, duration: -2400 * time.Millisecond}}
				}
				require.Len(t, cuts, len(scenes))
				for i, s := range scenes {
					assert.InDelta(t, reference.Texts[s.first].Start.Seconds(), cuts[i].At.Seconds(), 20)
					assert.InDelta(t, s.duration.Seconds(), cuts[i].Change.Seconds(), 0.5)
				}
			})
		}
	}
}

func Test_FindCuts_Ignores_Other_Speeds(t *testing.T) {
	english, _ := dialogue(t, 2, 300)
	subtitles := desynchronize(english, 24/23.976, 20*time.Second)
	alignment, err := Align(subtitles, english)
	require.NoError(t, err)

	cuts, err := FindCuts(subtitles, english, alignment)

	require.NoError(t, err)
	assert.Empty(t, cuts)
}

// The same lines are found at several times, but always match at the right one too.
func Test_FindCuts_Ignores_Repeated_Lyrics(t *testing.T) {
	english, _ := dialogue(t, 3, 150)
	for i := range 30 {
		english.Texts[60+i].Text = english.Texts[60+i%10].Text
	}

	cuts, err := FindCuts(english, english, Alignment{Ratio: 1})

	require.NoError(t, err)
	assert.Empty(t, cuts)
}

func Test_FindCuts_Without_Common_Words(t *testing.T) {
	english, _ := dialogue(t, 4, 10)

	cuts, err := FindCuts(Track{Language: English}, english, Alignment{Ratio: 1})

	require.NoError(t, err)
	assert.Empty(t, cuts)
}

package sync

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/prompt"
)

const (
	audioLabel    = "Audio #1 - English"
	embeddedLabel = "Subtitles #1 - French"
)

var englishAudio = videoInfo{references: []reference{
	{kind: referenceKindAudio, language: "eng", stream: 1, label: audioLabel, isDefault: true},
	{kind: referenceKindSubtitle, language: "fre", stream: 2, label: embeddedLabel},
}}

// scriptedPrompter gives planned answers and records questions.
type scriptedPrompter struct {
	prompt.Prompter
	answers   []string
	questions []string
	options   [][]string
}

func (p *scriptedPrompter) Select(label string, options []string, defaultOption string) (string, error) {
	p.questions = append(p.questions, label)
	p.options = append(p.options, options)
	if len(p.answers) == 0 {
		return defaultOption, nil
	}
	answer := p.answers[0]
	p.answers = p.answers[1:]
	return answer, nil
}

func newJob(video, language string) syncJob {
	return syncJob{video: video + ".mkv", subtitle: video + "." + language + ".srt", language: language}
}

func Test_SelectReferences_Asks_Once_For_Similar_Videos(t *testing.T) {
	jobs := []syncJob{
		newJob("S01E01", "eng"), newJob("S01E01", "fre"),
		newJob("S01E02", "eng"), newJob("S01E02", "fre"),
		newJob("S01E03", "fre"),
	}
	videos := map[string]videoInfo{"S01E01.mkv": englishAudio, "S01E02.mkv": englishAudio, "S01E03.mkv": englishAudio}
	p := &scriptedPrompter{answers: []string{audioLabel, embeddedLabel}}

	selected, err := selectReferences(p, jobs, videos, "", "")

	require.NoError(t, err)
	assert.Equal(t, []string{
		"Match the English subtitles of 2 videos against",
		// English files are no longer proposed, so all episodes have the same choices.
		"Match the French subtitles of 3 videos against",
	}, p.questions)
	assert.Equal(t, [][]string{
		{audioLabel, embeddedLabel, "Subtitle file - French - *.fre.srt", optionSkip},
		{audioLabel, embeddedLabel, optionSkip},
	}, p.options)
	require.Len(t, selected, 5)
	for _, job := range selected {
		assert.Equal(t, map[string]int{"eng": 1, "fre": 2}[job.language], job.reference.stream, job.subtitle)
	}
}

func Test_SelectReferences_Asks_Once_For_Subtitles_Not_Named_After_Videos(t *testing.T) {
	var jobs []syncJob
	for _, episode := range []string{"S01E01", "S01E02"} {
		for _, language := range []string{"eng", "fre"} {
			job := newJob(episode, language)
			job.subtitle = "Downloaded " + job.subtitle
			jobs = append(jobs, job)
		}
	}
	videos := map[string]videoInfo{"S01E01.mkv": englishAudio, "S01E02.mkv": englishAudio}
	p := &scriptedPrompter{answers: []string{"Subtitle file - French - *.fre.srt"}}

	selected, err := selectReferences(p, jobs, videos, "", "")

	require.NoError(t, err)
	assert.Len(t, p.questions, 1)
	require.Len(t, selected, 2)
	assert.Equal(t, "Downloaded S01E01.fre.srt", selected[0].reference.file)
	assert.Equal(t, "Downloaded S01E02.fre.srt", selected[1].reference.file)
}

func Test_SelectReferences_Leaves_Reference_Files_As_Is(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newJob("Movie", "fre")}
	p := &scriptedPrompter{answers: []string{"Subtitle file - French - *.fre.srt"}}

	selected, err := selectReferences(p, jobs, map[string]videoInfo{"Movie.mkv": englishAudio}, "", "")

	require.NoError(t, err)
	assert.Len(t, p.questions, 1)
	require.Len(t, selected, 1)
	assert.Equal(t, "Movie.eng.srt", selected[0].subtitle)
	assert.Equal(t, "Movie.fre.srt", selected[0].reference.file)
}

func Test_SelectReferences_Skips_Subtitles(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newJob("Movie", "fre")}
	p := &scriptedPrompter{answers: []string{optionSkip, "Subtitle file - English - *.eng.srt"}}

	selected, err := selectReferences(p, jobs, map[string]videoInfo{"Movie.mkv": englishAudio}, "", "")

	require.NoError(t, err)
	require.Len(t, selected, 1)
	assert.Equal(t, "Movie.fre.srt", selected[0].subtitle)
	assert.Equal(t, "Movie.eng.srt", selected[0].reference.file)
}

func Test_SelectReferences_Never_Assumes_That_Files_Are_On_Time(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newJob("Movie", "fre")}

	selected, err := selectReferences(prompt.NewAuto(), jobs, map[string]videoInfo{"Movie.mkv": {}}, "", "")

	require.NoError(t, err)
	assert.Empty(t, selected)
}

func Test_SelectReferences_Groups_Each_Video_Once(t *testing.T) {
	first, second := newJob("S01E02", "fre"), newJob("S01E02", "fre")
	second.subtitle = "Other S01E02.fre.srt"
	jobs := []syncJob{newJob("S01E01", "fre"), first, second}
	videos := map[string]videoInfo{"S01E01.mkv": englishAudio, "S01E02.mkv": englishAudio}

	group := nextGroup(jobs, func(job syncJob) []reference { return videos[job.video].references })

	assert.Equal(t, 2, len(group.jobs))
	assert.False(t, slices.Contains(group.jobs, second))
}

func Test_SelectReferences_Skips_Videos_Without_References(t *testing.T) {
	jobs := []syncJob{newJob("Movie A", "eng"), newJob("Movie B", "eng")}
	videos := map[string]videoInfo{"Movie A.mkv": {}, "Movie B.mkv": englishAudio}

	selected, err := selectReferences(prompt.NewAuto(), jobs, videos, "", "")

	require.NoError(t, err)
	require.Len(t, selected, 1)
	assert.Equal(t, "Movie B.eng.srt", selected[0].subtitle)
}

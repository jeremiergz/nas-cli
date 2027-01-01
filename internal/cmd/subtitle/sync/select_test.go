package sync

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/prompt"
)

const (
	audioLabel    = "\uf028  Audio #1 - 🇺🇸 English"
	embeddedLabel = "\uf20a  Subtitles #1 - 🇫🇷 French"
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

func newForcedJob(video, language string) syncJob {
	job := newJob(video, language)
	job.subtitle = video + "." + language + ".forced.srt"
	job.forced = true
	return job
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
		{audioLabel, embeddedLabel, "\uf15c  Subtitle file - 🇫🇷 French - *.fre.srt", optionSkip},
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
	p := &scriptedPrompter{answers: []string{"\uf15c  Subtitle file - 🇫🇷 French - *.fre.srt"}}

	selected, err := selectReferences(p, jobs, videos, "", "")

	require.NoError(t, err)
	assert.Len(t, p.questions, 1)
	require.Len(t, selected, 2)
	assert.Equal(t, "Downloaded S01E01.fre.srt", selected[0].reference.file)
	assert.Equal(t, "Downloaded S01E02.fre.srt", selected[1].reference.file)
}

func Test_SelectReferences_Leaves_Reference_Files_As_Is(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newJob("Movie", "fre")}
	p := &scriptedPrompter{answers: []string{"\uf15c  Subtitle file - 🇫🇷 French - *.fre.srt"}}

	selected, err := selectReferences(p, jobs, map[string]videoInfo{"Movie.mkv": englishAudio}, "", "")

	require.NoError(t, err)
	assert.Len(t, p.questions, 1)
	require.Len(t, selected, 1)
	assert.Equal(t, "Movie.eng.srt", selected[0].subtitle)
	assert.Equal(t, "Movie.fre.srt", selected[0].reference.file)
}

func Test_SelectReferences_Skips_Subtitles(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newJob("Movie", "fre")}
	p := &scriptedPrompter{answers: []string{optionSkip, "\uf15c  Subtitle file - 🇺🇸 English - *.eng.srt"}}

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

func Test_SelectReferences_Matches_Forced_Subtitles_Against_Synchronized_Ones(t *testing.T) {
	// In alphabetical order, forced ones come first.
	jobs := []syncJob{
		newForcedJob("S01E01", "fre"), newJob("S01E01", "fre"),
		newForcedJob("S01E02", "fre"), newJob("S01E02", "fre"),
	}
	videos := map[string]videoInfo{"S01E01.mkv": englishAudio, "S01E02.mkv": englishAudio}
	p := &scriptedPrompter{}

	selected, err := selectReferences(p, jobs, videos, "", "")

	require.NoError(t, err)
	assert.Equal(t, []string{
		"Match the French subtitles of 2 videos against",
		"Match the forced French subtitles of 2 videos against",
	}, p.questions)
	assert.Equal(t, [][]string{
		{audioLabel, embeddedLabel, optionSkip},
		{audioLabel, embeddedLabel, "\uf15c  Subtitle file - 🇫🇷 French - *.fre.srt - synchronized", optionSkip},
	}, p.options)
	require.Len(t, selected, 4)
	for _, job := range selected[:2] {
		assert.False(t, job.forced)
		assert.Equal(t, audioLabel, job.reference.label)
	}
	for i, job := range selected[2:] {
		assert.True(t, job.forced)
		assert.Equal(t, referenceKindSynchronizedFile, job.reference.kind)
		assert.Equal(t, selected[i].outFile(), job.reference.file)
	}
}

func Test_SelectReferences_Matches_Forced_Subtitles_Against_Embedded_Ones(t *testing.T) {
	videos := map[string]videoInfo{"Movie.mkv": englishAudio}
	tests := map[string]struct {
		jobs    []syncJob
		answers []string
	}{
		"without full ones":     {jobs: []syncJob{newForcedJob("Movie", "fre")}},
		"with skipped ones":     {jobs: []syncJob{newForcedJob("Movie", "fre"), newJob("Movie", "fre")}, answers: []string{optionSkip}},
		"with another language": {jobs: []syncJob{newForcedJob("Movie", "fre"), newJob("Movie", "eng")}, answers: []string{optionSkip}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			selected, err := selectReferences(&scriptedPrompter{answers: tt.answers}, tt.jobs, videos, "", "")

			require.NoError(t, err)
			require.Len(t, selected, 1)
			assert.Equal(t, embeddedLabel, selected[0].reference.label)
		})
	}
}

func Test_SelectReferences_Matches_Forced_Subtitles_Against_Reference_Files(t *testing.T) {
	jobs := []syncJob{newJob("Movie", "eng"), newForcedJob("Movie", "fre"), newJob("Movie", "fre")}
	p := &scriptedPrompter{answers: []string{"\uf15c  Subtitle file - 🇫🇷 French - *.fre.srt"}}

	selected, err := selectReferences(p, jobs, map[string]videoInfo{"Movie.mkv": englishAudio}, "", "")

	require.NoError(t, err)
	require.Len(t, selected, 2)
	assert.True(t, selected[1].forced)
	assert.Equal(t, referenceKindSubtitleFile, selected[1].reference.kind)
	assert.Equal(t, "Movie.fre.srt", selected[1].reference.file)
}

func Test_WithVideoLanguage_Keeps_Language_Of_Synchronized_Subtitles(t *testing.T) {
	videoLang = "en"
	t.Cleanup(func() { videoLang = "" })
	references := []reference{{kind: referenceKindAudio}, synchronizedReference(newJob("Movie", "fre"))}

	got := withVideoLanguage(references)

	assert.Equal(t, "eng", got[0].language)
	assert.Equal(t, "fre", got[1].language)
	assert.Empty(t, references[0].language, "the original list must not change")
}

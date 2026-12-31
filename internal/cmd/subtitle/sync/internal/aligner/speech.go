package aligner

import (
	"math"

	"github.com/samber/lo"
)

// A few subtitles can match speech by chance, so each of them only adds a little to the score.
const maxSpeechScorePerText = 0.25

// speechMatcher scores alignments by whether subtitles are shown while someone speaks.
type speechMatcher struct {
	subtitles Track
	// Running total of speech above the average, one value per step.
	cumulated []float64
}

func newSpeechMatcher(subtitles, reference Track) *speechMatcher {
	matcher := &speechMatcher{subtitles: subtitles}
	if len(reference.Texts) == 0 {
		return matcher
	}

	parts := reference.Parts
	if len(parts) == 0 {
		parts = []Part{{End: reference.Texts[len(reference.Texts)-1].End}}
	}

	count := int(parts[len(parts)-1].End.Seconds()/step) + 1
	isSpeech, isKnown := make([]bool, count), make([]bool, count)
	for _, text := range reference.Texts {
		mark(isSpeech, int(text.Start.Seconds()/step), int(math.Ceil(text.End.Seconds()/step)))
	}
	for _, part := range parts {
		mark(isKnown, int(part.Start.Seconds()/step), int(part.End.Seconds()/step)+1)
	}

	average := float64(lo.Count(isSpeech, true)) / float64(lo.Count(isKnown, true))
	matcher.cumulated = make([]float64, count+1)
	for i := range count {
		value := 0.0
		// Unknown parts are not silent: they must not count at all.
		if isKnown[i] {
			value = -average
			if isSpeech[i] {
				value = 1 - average
			}
		}
		matcher.cumulated[i+1] = matcher.cumulated[i] + value
	}
	return matcher
}

func mark(steps []bool, first, end int) {
	for i := max(0, first); i < min(len(steps), end); i++ {
		steps[i] = true
	}
}

// scores returns the log-likelihood ratio of each offset, assuming that wrong offsets
// have normally distributed amounts of speech.
func (m *speechMatcher) scores(ratio float64) []float64 {
	scores := make([]float64, offsetsCount)
	if len(m.cumulated) == 0 {
		return scores
	}

	upTo := func(t float64) float64 {
		return m.cumulated[max(0, min(len(m.cumulated)-1, int(math.Round(t/step))))]
	}
	var sum, squares float64
	for i := range scores {
		offset := offsetAt(i)
		for _, text := range m.subtitles.Texts {
			scores[i] += upTo(ratio*text.End.Seconds()+offset) - upTo(ratio*text.Start.Seconds()+offset)
		}
		sum += scores[i]
		squares += scores[i] * scores[i]
	}

	mean := sum / float64(offsetsCount)
	deviation := math.Sqrt(max(0, squares/float64(offsetsCount)-mean*mean))
	if deviation == 0 {
		return make([]float64, offsetsCount)
	}

	highest := 0.0
	for i, score := range scores {
		normalized := max(0, score-mean) / deviation
		scores[i] = normalized * normalized / 2
		highest = max(highest, scores[i])
	}
	if limit := maxSpeechScorePerText * float64(len(m.subtitles.Texts)); highest > limit {
		for i := range scores {
			scores[i] *= limit / highest
		}
	}
	return scores
}

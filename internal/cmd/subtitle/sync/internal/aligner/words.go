package aligner

import (
	"math"
	"slices"
	"time"
)

const (
	// How far apart the same word can be in both tracks, in seconds.
	tolerance = 1.0

	// Share of words expected to match. It is low because of translations and speech recognition errors.
	matchRate = 0.3

	// Keeps a single text, such as repeated lyrics, from weighing too much.
	maxTextScore = 6.0
)

// wordMatcher scores alignments by the words that both tracks have at the same time.
type wordMatcher struct {
	// Words of each subtitle that are also in the reference.
	texts [][]matchedWord
}

type matchedWord struct {
	time       float64
	references []float64
	// Rare words score higher than common ones.
	score float64
}

func newWordMatcher(subtitles, reference Track) (*wordMatcher, error) {
	translate, err := translator(reference.Language, subtitles.Language)
	if err != nil {
		return nil, err
	}

	references := map[string][]float64{}
	for _, text := range reference.Texts {
		for _, word := range timedWords(text) {
			for _, key := range translate(word.text) {
				references[key] = append(references[key], word.time)
			}
		}
	}

	matcher := &wordMatcher{}
	for _, text := range subtitles.Texts {
		var matched []matchedWord
		for _, word := range timedWords(text) {
			key := stem(word.text)
			times := references[key]
			if key == "" || len(times) == 0 {
				continue
			}
			chance := min(1, float64(len(times))*2*tolerance/maxOffset)
			matched = append(matched, matchedWord{
				time:       word.time,
				references: times,
				score:      math.Log((matchRate + (1-matchRate)*chance) / chance),
			})
		}
		if len(matched) > 0 {
			matcher.texts = append(matcher.texts, matched)
		}
	}
	return matcher, nil
}

// translator returns a function that gives the possible stems of a word in the other language.
func translator(from, to string) (func(word string) []string, error) {
	if from == to && from != "" {
		return func(word string) []string { return []string{stem(word)} }, nil
	}

	all, err := dictionaries()
	if err != nil {
		return nil, err
	}
	var used []*dictionary
	for language, dictionary := range all {
		if (from == "" || from == language) && language != to {
			used = append(used, dictionary)
		}
	}

	return func(word string) []string {
		// Names and numbers are often the same in both languages.
		stems := []string{stem(word)}
		for _, dictionary := range used {
			stems = append(stems, dictionary.translate(word)...)
		}
		slices.Sort(stems)
		return slices.Compact(stems)
	}, nil
}

type timedWord struct {
	time float64
	text string
}

// timedWords estimates when each word is said from its position in the text.
func timedWords(text Text) []timedWord {
	words := splitWords(text.Text)
	total := 0
	for _, word := range words {
		total += len(word) + 1
	}

	timed := make([]timedWord, len(words))
	position := 0.0
	for i, word := range words {
		length := float64(len(word) + 1)
		timed[i] = timedWord{
			time: text.Start.Seconds() + (text.End-text.Start).Seconds()*(position+length/2)/float64(total),
			text: word,
		}
		position += length
	}
	return timed
}

// scores returns the log-likelihood ratio of each offset.
func (m *wordMatcher) scores(ratio float64) []float64 {
	total := make([]float64, offsetsCount)
	textScores := make([]float64, offsetsCount)
	// Last word counted at each offset: a word only counts once, even if it is repeated.
	lastWord := make([]int, offsetsCount)
	var scored []int
	wordID := 0

	for _, text := range m.texts {
		for _, word := range text {
			wordID++
			for _, reference := range word.references {
				offset := reference - ratio*word.time + maxOffset
				first := max(0, int(math.Ceil((offset-tolerance)/step)))
				last := min(offsetsCount-1, int(math.Floor((offset+tolerance)/step)))
				for i := first; i <= last; i++ {
					if lastWord[i] == wordID {
						continue
					}
					lastWord[i] = wordID
					if textScores[i] == 0 {
						scored = append(scored, i)
					}
					textScores[i] += word.score
				}
			}
		}
		for _, i := range scored {
			total[i] += min(maxTextScore, textScores[i])
			textScores[i] = 0
		}
		scored = scored[:0]
	}
	return total
}

// refineSpeed makes the alignment more precise, and chooses between nearly identical speeds.
// 23.976 and 24 fps are only seconds apart over a whole film: both match, but one matches more closely.
func (m *wordMatcher) refineSpeed(initial Alignment) Alignment {
	const (
		nearlySame = 0.002

		// How much closer words must be to change the speed, which is rarely needed. In simulations, more than
		// this missed real changes in 20-minute episodes, and less changed the speed of short videos by mistake.
		minGain = 0.005
	)

	_, middle := m.refineOffset(initial)
	var best Alignment
	bestScore := math.Inf(-1)
	for _, ratio := range ratios {
		if math.Abs(ratio/initial.Ratio-1) > nearlySame {
			continue
		}
		candidate := initial
		candidate.Ratio = ratio
		candidate.Offset = initial.Convert(middle) - time.Duration(float64(middle)*ratio)
		candidate, _ = m.refineOffset(candidate)

		score := m.closeness(candidate)
		if ratio != 1 {
			score *= 1 - minGain
		}
		if score > bestScore {
			best, bestScore = candidate, score
		}
	}
	return best
}

// refineOffset also returns the average time of the words that match.
func (m *wordMatcher) refineOffset(alignment Alignment) (refined Alignment, middle time.Duration) {
	const minGaps = 8

	for range 3 {
		alignment.Matches = 0
		var gaps []float64
		sum := 0.0
		for _, text := range m.texts {
			isMatched := false
			for _, word := range text {
				if gap := word.gap(alignment); math.Abs(gap) <= tolerance {
					gaps = append(gaps, gap)
					sum += word.time
					isMatched = true
				}
			}
			if isMatched {
				alignment.Matches++
			}
		}
		if len(gaps) == 0 {
			return alignment, 0
		}
		middle = seconds(sum / float64(len(gaps)))
		if len(gaps) < minGaps {
			return alignment, middle
		}
		alignment.Offset += seconds(median(gaps))
	}
	return alignment, middle
}

// closeness is higher when matching words are closer to each other.
func (m *wordMatcher) closeness(alignment Alignment) float64 {
	total := 0.0
	for _, text := range m.texts {
		score := 0.0
		for _, word := range text {
			score += word.score * max(0, 1-math.Abs(word.gap(alignment))/tolerance)
		}
		total += min(maxTextScore, score)
	}
	return total
}

func (w matchedWord) gap(alignment Alignment) float64 {
	return closestGap(w.references, alignment.Convert(seconds(w.time)).Seconds())
}

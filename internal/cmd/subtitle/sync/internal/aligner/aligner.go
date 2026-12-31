// Package aligner finds how to retime subtitles so that they match a reference:
// what is said in a video, or other subtitles.
//
// It relies on the words they have in common, translated if needed, and on when people speak.
package aligner

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"time"
)

// ErrUncertain is returned when no alignment clearly stands out.
var ErrUncertain = errors.New("no reliable match found")

// Text is something said or shown between two times.
type Text struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

// Track is a list of texts, ordered by time.
type Track struct {
	// Language is an ISO 639-2 code, or empty if unknown.
	Language string
	Texts    []Text

	// Parts are the only parts of the track that are known. If empty, all of it is.
	Parts []Part
}

// Part is a time range of a track.
type Part struct {
	Start time.Duration
	End   time.Duration
}

// Alignment converts subtitle times into reference times.
type Alignment struct {
	Ratio  float64
	Offset time.Duration

	// Matches is the number of subtitles that share words with the reference.
	Matches int

	// Confidence is a log-likelihood ratio between this alignment and the next best one.
	Confidence float64
}

// Convert returns the reference time of a subtitle time.
func (a Alignment) Convert(t time.Duration) time.Duration {
	return time.Duration(float64(t)*a.Ratio) + a.Offset
}

// withSimilarSpeeds returns the alignment with its own speed and nearly identical ones, all giving the same time
// to middle, which is a subtitle time.
func (a Alignment) withSimilarSpeeds(middle time.Duration) []Alignment {
	const nearlySame = 0.002

	var alignments []Alignment
	for _, ratio := range ratios {
		if math.Abs(ratio/a.Ratio-1) <= nearlySame {
			candidate := a
			candidate.Ratio = ratio
			candidate.Offset = a.Convert(middle) - time.Duration(float64(middle)*ratio)
			alignments = append(alignments, candidate)
		}
	}
	return alignments
}

// MinConfidence is the confidence under which an alignment is rejected. In tests, subtitles of another video
// reached 16, while the right ones got hundreds, or about 30 with only a few minutes of dialogue.
const MinConfidence = 20

// Durations are in seconds.
const (
	maxOffset = 600.0
	step      = 0.2

	// Alignments closer than this are considered the same.
	sameAlignment = 4.0

	offsetsCount = int(2*maxOffset/step) + 1
)

// Speed changes between videos at 23.976, 24 and 25 frames per second.
var ratios = []float64{
	1,
	24 / 23.976, 23.976 / 24,
	25 / 23.976, 23.976 / 25,
	25.0 / 24, 24.0 / 25,
}

// Align finds how to retime subtitles to match the reference.
// With [ErrUncertain], it also returns the best alignment found.
func Align(subtitles, reference Track) (Alignment, error) {
	words, err := newWordMatcher(subtitles, reference)
	if err != nil {
		return Alignment{}, err
	}
	speech := newSpeechMatcher(subtitles, reference)

	scores := make([][]float64, len(ratios))
	bestRatio, bestOffset := 0, 0
	for i, ratio := range ratios {
		scores[i] = words.scores(ratio)
		for j, score := range speech.scores(ratio) {
			scores[i][j] += score
			if scores[i][j] > scores[bestRatio][bestOffset] {
				bestRatio, bestOffset = i, j
			}
		}
	}

	best := Alignment{Ratio: ratios[bestRatio], Offset: seconds(offsetAt(bestOffset))}
	best.Confidence = scores[bestRatio][bestOffset] - nextBestScore(scores, best, subtitles)
	best = refineStart(words.refineSpeed(best), subtitles, reference)

	if best.Confidence < MinConfidence {
		return best, ErrUncertain
	}
	return best, nil
}

// nextBestScore ignores alignments that are nearly the same as the best one.
func nextBestScore(scores [][]float64, best Alignment, subtitles Track) float64 {
	if len(subtitles.Texts) == 0 {
		return 0
	}
	// The first and last times are not reliable: ads may be shown hours after the end.
	middle := subtitles.Texts[len(subtitles.Texts)/2].Start

	highest := math.Inf(-1)
	for i, ratio := range ratios {
		// Alignments with different ratios are compared by the times they give in the middle.
		sameOffset := (best.Convert(middle) - time.Duration(float64(middle)*ratio)).Seconds()
		for j, score := range scores[i] {
			if math.Abs(offsetAt(j)-sameOffset) > sameAlignment {
				highest = max(highest, score)
			}
		}
	}
	return highest
}

// refineStart makes subtitles appear when someone starts speaking.
// Words are not enough for that: subtitles outlast speech, so the times estimated for their words are late.
func refineStart(alignment Alignment, subtitles, reference Track) Alignment {
	const (
		maxGap  = time.Second
		minGaps = 8
	)

	subtitleStarts, referenceStarts := startsAfterPause(subtitles), startsAfterPause(reference)
	if len(referenceStarts) == 0 {
		return alignment
	}

	for range 3 {
		var gaps []time.Duration
		for _, start := range subtitleStarts {
			if gap := closestGap(referenceStarts, alignment.Convert(start)); gap.Abs() <= maxGap {
				gaps = append(gaps, gap)
			}
		}
		if len(gaps) < minGaps {
			break
		}
		alignment.Offset += median(gaps)
	}
	return alignment
}

// startsAfterPause returns when speech resumes. Other starts depend on how sentences were split.
func startsAfterPause(track Track) []time.Duration {
	const minPause = 500 * time.Millisecond

	var starts []time.Duration
	var previousEnd time.Duration
	parts := track.Parts
	for _, text := range track.Texts {
		// Someone may already be speaking when a part starts.
		for len(parts) > 0 && parts[0].Start <= text.Start {
			previousEnd = max(previousEnd, parts[0].Start)
			parts = parts[1:]
		}
		if text.Start-previousEnd >= minPause {
			starts = append(starts, text.Start)
		}
		previousEnd = max(previousEnd, text.End)
	}
	return starts
}

// closestGap requires at least one time.
func closestGap[T time.Duration | float64](times []T, from T) T {
	closest := times[0] - from
	for _, t := range times[1:] {
		if gap := t - from; max(gap, -gap) < max(closest, -closest) {
			closest = gap
		}
	}
	return closest
}

func median[T cmp.Ordered](values []T) T {
	slices.Sort(values)
	return values[len(values)/2]
}

func offsetAt(index int) float64 {
	return float64(index)*step - maxOffset
}

func seconds(s float64) time.Duration {
	return time.Duration(s * float64(time.Second))
}

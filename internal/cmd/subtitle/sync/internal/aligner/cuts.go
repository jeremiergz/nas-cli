package aligner

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Cut is where subtitles stop matching the reference with the same offset as before, because they were made
// for a video with more or fewer scenes.
type Cut struct {
	// At is the reference time of the first words found after the cut.
	At time.Duration

	// Change is what the offset increases by. It is negative if scenes are missing from the reference.
	Change time.Duration
}

const (
	// Durations are in seconds.
	maxShift = 120.0
	minCut   = 1.0

	// Words are compared in groups that last about as long as a subtitle.
	groupDuration = 3.0

	// How much better than the previous shift another one must be, on the same scale as the confidence.
	cutCost = 20.0

	shiftsCount = int(2*maxShift/step) + 1
	noShift     = shiftsCount / 2
)

// FindCuts returns where the offset changes in the reference, ordered by time.
func FindCuts(subtitles, reference Track, alignment Alignment) ([]Cut, error) {
	// Going through the reference rather than the subtitles only takes into account what is known of it.
	words, err := newWordMatcher(reference, subtitles)
	if err != nil {
		return nil, err
	}
	groups := words.groups()
	if len(groups) == 0 {
		return nil, nil
	}

	// A cut in a short video can be mistaken for a slightly different speed.
	middle := subtitles.Texts[len(subtitles.Texts)/2].Start
	var shifts []int
	highest := math.Inf(-1)
	for _, candidate := range alignment.withSimilarSpeeds(middle) {
		if candidateShifts, score := bestShifts(groups, candidate); score > highest {
			shifts, highest = candidateShifts, score
		}
	}

	var cuts []Cut
	current := shifts[0]
	for i, shift := range shifts {
		change := float64(shift-current) * step
		if math.Abs(change) >= minCut {
			cuts = append(cuts, Cut{At: seconds(groups[i][0].time), Change: seconds(change)})
			current = shift
		}
	}
	return cuts, nil
}

// groups splits words by time.
func (m *wordMatcher) groups() [][]matchedWord {
	words := slices.Concat(m.texts...)
	slices.SortStableFunc(words, func(a, b matchedWord) int { return cmp.Compare(a.time, b.time) })

	var groups [][]matchedWord
	for _, word := range words {
		if last := len(groups) - 1; last >= 0 && word.time-groups[last][0].time < groupDuration {
			groups[last] = append(groups[last], word)
		} else {
			groups = append(groups, []matchedWord{word})
		}
	}
	return groups
}

// bestShifts returns the shift of each group that gives the highest total score, less the cost of cuts.
func bestShifts(groups [][]matchedWord, alignment Alignment) (shifts []int, score float64) {
	highest := func(totals []float64) int {
		best := noShift
		for i, total := range totals {
			if total > totals[best] {
				best = i
			}
		}
		return best
	}

	totals := make([]float64, shiftsCount)
	// Where each total comes from, to go back from the last group to the first one.
	previous := make([][]int, len(groups))
	for i, group := range groups {
		best := highest(totals)
		afterCut := totals[best] - cutCost
		previous[i] = make([]int, shiftsCount)
		for j, score := range shiftScores(group, alignment) {
			previous[i][j] = j
			if afterCut > totals[j] {
				totals[j], previous[i][j] = afterCut, best
			}
			totals[j] += score
		}
	}

	shift := highest(totals)
	score = totals[shift]
	shifts = make([]int, len(groups))
	for i := len(groups) - 1; i >= 0; i-- {
		shifts[i] = shift
		shift = previous[i][shift]
	}
	return shifts, score
}

// shiftScores returns how well words match with each shift.
func shiftScores(words []matchedWord, alignment Alignment) []float64 {
	scores := make([]float64, shiftsCount)
	// What scores would be if all the words that match were at the exact time.
	exactScores := make([]float64, shiftsCount)
	for _, word := range words {
		// A word only counts once, for its closest match.
		closeness := map[int]float64{}
		for _, subtitle := range word.references {
			shift := word.time - alignment.Convert(seconds(subtitle)).Seconds() + maxShift
			first := max(0, int(math.Ceil((shift-tolerance)/step)))
			last := min(shiftsCount-1, int(math.Floor((shift+tolerance)/step)))
			for i := first; i <= last; i++ {
				closeness[i] = max(closeness[i], 1-math.Abs(float64(i)*step-shift)/tolerance)
			}
		}
		for i, c := range closeness {
			scores[i] += word.score * c
			exactScores[i] += word.score
		}
	}
	for i, exact := range exactScores {
		// Capping the score itself would hide that some shifts are closer than others.
		if exact > maxTextScore {
			scores[i] *= maxTextScore / exact
		}
	}
	return scores
}

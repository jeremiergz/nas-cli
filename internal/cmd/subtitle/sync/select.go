package sync

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pterm/pterm"
	"github.com/samber/lo"

	"github.com/jeremiergz/nas-cli/internal/prompt"
)

const optionSkip = "None, leave as is"

// jobGroup is a set of subtitles with the same choices, such as those of a season.
type jobGroup struct {
	jobs []syncJob
	// By job, then in the same order as labels.
	references [][]reference
	labels     []string
}

// selectReferences asks what to match subtitles against, once per group. Skipped subtitles are left out,
// as well as those with nothing to match, and those used as a reference: they are already on time.
//
// Forced subtitles come last, to be matched against full ones once these are synchronized.
func selectReferences(
	p prompt.Prompter,
	jobs []syncJob,
	videos map[string]videoInfo,
	kind referenceKind,
	language string,
) ([]syncJob, error) {
	var selected []syncJob
	aligned, unaligned := map[string]bool{}, map[string]bool{}

	forced, full := lo.FilterReject(jobs, func(job syncJob, _ int) bool { return job.forced })
	remaining := slices.Concat(full, forced)
	for len(remaining) > 0 {
		group := nextGroup(remaining, func(job syncJob) []reference {
			references := slices.Clone(videos[job.video].references)
			for _, other := range jobs {
				if other.video != job.video || other.subtitle == job.subtitle || other.forced {
					continue
				}
				if !unaligned[other.subtitle] {
					r := fileReference(other)
					r.isOnTime = aligned[other.subtitle]
					references = append(references, r)
				} else if job.forced {
					references = append(references, synchronizedReference(other))
				}
			}
			return withVideoLanguage(filterReferences(references, kind, language))
		})
		remaining = slices.DeleteFunc(slices.Clone(remaining), func(job syncJob) bool {
			return slices.Contains(group.jobs, job)
		})
		if len(group.labels) == 0 {
			for _, job := range group.jobs {
				pterm.Warning.Printfln("Skipped subtitle %s because there is nothing suitable to match it against", job.subtitle)
			}
			continue
		}

		defaultOption := optionSkip
		if r, ok := defaultReference(group.jobs[0], group.references[0]); ok {
			defaultOption = r.label
		}
		answer, err := p.Select(group.question(), append(slices.Clone(group.labels), optionSkip), defaultOption)
		if err != nil {
			return nil, err
		}
		if answer == optionSkip {
			continue
		}

		index := slices.Index(group.labels, answer)
		for i, job := range group.jobs {
			job.reference = group.references[i][index]
			if job.reference.kind == referenceKindSubtitleFile {
				aligned[job.reference.file] = true
			}
			unaligned[job.subtitle] = true
			selected = append(selected, job)
		}
		remaining = slices.DeleteFunc(remaining, func(job syncJob) bool {
			if aligned[job.subtitle] {
				pterm.Info.Printfln("%s is used as a reference and will be left as is", job.subtitle)
			}
			return aligned[job.subtitle]
		})
	}
	return selected, nil
}

// nextGroup returns the first job, and those of other videos with the same choices.
func nextGroup(jobs []syncJob, referencesOf func(job syncJob) []reference) jobGroup {
	var group jobGroup
	videos := map[string]bool{}
	for i, job := range jobs {
		references := referencesOf(job)
		labels := make([]string, len(references))
		for j, r := range references {
			labels[j] = r.label
		}

		if i == 0 {
			group.labels = labels
		} else if job.language != group.jobs[0].language || job.forced != group.jobs[0].forced ||
			videos[job.video] || !slices.Equal(labels, group.labels) {
			continue
		}
		videos[job.video] = true
		group.jobs = append(group.jobs, job)
		group.references = append(group.references, references)
	}
	return group
}

func (g jobGroup) question() string {
	if len(g.jobs) == 1 {
		return fmt.Sprintf("Match %s against", g.jobs[0].subtitle)
	}
	kind := ""
	if g.jobs[0].forced {
		kind = "forced "
	}
	return fmt.Sprintf("Match the %s%s subtitles of %d videos against", kind, displayLanguage(g.jobs[0].language), len(g.jobs))
}

func fileReference(job syncJob) reference {
	// Without the name of the video, the label is the same for all episodes.
	extension := filepath.Ext(job.subtitle)
	name := "*" + filepath.Ext(strings.TrimSuffix(job.subtitle, extension)) + extension
	return reference{
		kind:     referenceKindSubtitleFile,
		language: job.language,
		stream:   -1,
		file:     job.subtitle,
		label:    fmt.Sprintf("%s  Subtitle file - %s - %s", iconSubtitleFile, displayLanguageWithFlag(job.language), name),
	}
}

// synchronizedReference is the file that a job saves.
func synchronizedReference(job syncJob) reference {
	r := fileReference(job)
	r.kind = referenceKindSynchronizedFile
	r.file = job.outFile()
	r.label += " - synchronized"
	r.isOnTime = true
	return r
}

// withVideoLanguage applies --video-lang, except to subtitles being synchronized as their own language is known.
func withVideoLanguage(references []reference) []reference {
	if videoLang == "" {
		return references
	}
	return lo.Map(references, func(r reference, _ int) reference {
		if r.kind != referenceKindSynchronizedFile {
			r.language = normalizeLanguage(videoLang)
		}
		return r
	})
}

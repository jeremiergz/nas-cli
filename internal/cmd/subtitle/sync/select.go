package sync

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pterm/pterm"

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
func selectReferences(
	p prompt.Prompter,
	jobs []syncJob,
	videos map[string]videoInfo,
	kind referenceKind,
	language string,
) ([]syncJob, error) {
	var selected []syncJob
	aligned, unaligned := map[string]bool{}, map[string]bool{}

	remaining := jobs
	for len(remaining) > 0 {
		group := nextGroup(remaining, func(job syncJob) []reference {
			references := slices.Clone(videos[job.video].references)
			for _, other := range jobs {
				if other.video == job.video && other.subtitle != job.subtitle && !other.forced && !unaligned[other.subtitle] {
					references = append(references, fileReference(other))
				}
			}
			return filterReferences(references, kind, language)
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

		// Only the user knows whether another subtitle file is on time.
		defaultOption := optionSkip
		if r := defaultReference(group.references[0]); r.kind != referenceKindSubtitleFile {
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
			if file := job.reference.file; file != "" {
				aligned[file] = true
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
		label:    fmt.Sprintf("Subtitle file - %s - %s", displayLanguage(job.language), name),
	}
}

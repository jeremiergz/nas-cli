package sync

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/parakeet"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/syncer"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

// Speech is recognized for one video at a time: more tasks only prepare the next ones.
const defaultMaxParallel = 2

var (
	syncDesc        = "Synchronize subtitles with the audio or the subtitles of their video"
	dryRun          bool
	maxParallel     int
	streamLang      string
	streamType      string
	subtitleLang    string
	videoExtensions []string
	videoLang       string
	yes             bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "sync <directory>",
		Aliases: []string{"sc"},
		Short:   syncDesc,
		Long: syncDesc + `.

Subtitles are the <name>.<language>.srt files of the directory, where the language is a 3-letter code.
Those that are not named after a video are paired with the remaining ones in alphabetical order, for each language.
Both the subtitles and what they are matched against must be in English or French, but not necessarily the same.

By default, they are matched against the English audio, or else the French one. Forced subtitles are rather matched against
full ones in the same language: those synchronized at the same time, or else those of the video.

The same offset and speed apply to a whole file. If scenes were added or removed, a warning tells where the timing changes.`,
		Args: cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			for _, c := range []string{cmdutil.CommandFFmpeg, cmdutil.CommandFFprobe} {
				if _, err := exec.LookPath(c); err != nil {
					return fmt.Errorf("command not found: %s", c)
				}
			}
			if videoLang != "" && !isSupportedLanguage(normalizeLanguage(videoLang)) {
				return fmt.Errorf("invalid value %s for --video-lang. Only English and French are supported", videoLang)
			}
			if streamType != "" && streamType != string(referenceKindAudio) && streamType != string(referenceKindSubtitle) {
				return fmt.Errorf("invalid value %s for --stream-type. Allowed values are %s, %s",
					streamType, referenceKindAudio, referenceKindSubtitle)
			}

			selectedDir := "."
			if len(args) > 0 {
				selectedDir = args[0]
			}

			err := fsutil.InitializeWorkingDir(selectedDir)
			if err != nil {
				return err
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			ctx := cmd.Context()

			subtitleFiles, err := fsutil.List(config.WD, []string{util.AcceptedSubtitleExtension}, nil, false)
			if err != nil {
				return err
			}
			if len(subtitleFiles) == 0 {
				ui.PrintSuccess("No subtitle to synchronize")
				return nil
			}

			videoFiles, err := media.Files(config.WD, videoExtensions, false)
			if err != nil {
				return err
			}
			if len(videoFiles) == 0 {
				ui.PrintSuccess("No video to synchronize subtitles with")
				return nil
			}

			matched, unpaired := matchingSubtitles(videoFiles, subtitleFiles, util.AcceptedSubtitleExtension)
			for _, u := range unpaired {
				ui.PrintWarning("Skipped %s that cannot be paired in order with the %s left without one",
					ui.Count(u.subtitles, u.kind.String()+" subtitle"), ui.Count(u.videos, "video"))
			}

			jobs := supportedJobs(matched, subtitleLang)
			if len(jobs) == 0 {
				ui.PrintSuccess("No subtitle to synchronize")
				return nil
			}

			jobs, videos := probeVideos(ctx, jobs)
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(jobs) == 0 {
				return errors.New("no video could be read")
			}

			displayList(out, config.WD, jobs, videos)
			if dryRun {
				return nil
			}

			var p prompt.Prompter
			if yes {
				p = prompt.NewAuto()
			} else {
				p = prompt.NewInteractive()
			}

			fmt.Fprintln(out)

			jobs, err = selectReferences(p, jobs, videos, referenceKind(streamType), normalizeLanguage(streamLang))
			if err != nil {
				return err
			}
			jobs = withSynchronizedReferences(withoutReplacements(jobs, subtitleFiles))
			if len(jobs) == 0 {
				ui.PrintSuccess("No subtitle to synchronize")
				return nil
			}
			if err := checkOutputs(jobs); err != nil {
				return err
			}

			modelPath, ok, err := prepareModel(ctx, out, p, jobs)
			if err != nil || !ok {
				return err
			}

			if !yes {
				// Separates the question from the previous answers.
				fmt.Fprintln(out)
			}
			shouldProcess, err := p.Confirm(fmt.Sprintf("Synchronize %s?", ui.Count(len(jobs), "subtitle")), true)
			if err != nil {
				return err
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			return process(ctx, out, jobs, videos, modelPath)
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().IntVarP(&maxParallel, "max-parallel", "p", defaultMaxParallel, "maximum number of parallel processes. 0 means --max-concurrent-threads")
	cmd.Flags().StringVar(&streamLang, "stream", "", "only match against streams with this ISO 639-3 language code")
	cmd.Flags().StringVar(&streamType, "stream-type", "", "only match against streams of this type (audio|sub)")
	cmd.Flags().StringVar(&subtitleLang, "sub-lang", "", "subtitle ISO 639-3 language code (defaults to the subtitle filename)")
	cmd.Flags().StringArrayVarP(&videoExtensions, "video-ext", "e", util.AcceptedVideoExtensions, "filter video files by extension")
	cmd.Flags().StringVar(&videoLang, "video-lang", "", "ISO 639-3 language code of what is matched against (defaults to stream metadata)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts, matching against the default choices")

	return cmd
}

func displayList(out io.Writer, wd string, jobs []syncJob, videos map[string]videoInfo) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(wd, ui.Count(len(videos), "video")))
	lw.Indent()
	for i, job := range jobs {
		if i == 0 || jobs[i-1].video != job.video {
			if i > 0 {
				lw.UnIndent()
			}
			lw.AppendItem(ui.IconVideo.Title(job.video))
			lw.Indent()
			for _, r := range videos[job.video].references {
				lw.AppendItem(r.label)
			}
		}
		lw.AppendItem(ui.SubtitleFile(job.subtitle))
	}
	fmt.Fprintln(out, lw.Render())
}

type syncJob struct {
	video    string
	subtitle string
	language string
	forced   bool

	reference reference
}

func (j syncJob) outFile() string {
	return outputSubtitleName(j.video, j.language, j.forced)
}

// supportedJobs normalizes the language of subtitles, and leaves out unsupported ones.
func supportedJobs(jobs []syncJob, languageOverride string) []syncJob {
	var supported []syncJob
	for _, job := range jobs {
		job.language = normalizeLanguage(job.language)
		if languageOverride != "" {
			job.language = normalizeLanguage(languageOverride)
		}
		if !isSupportedLanguage(job.language) {
			ui.PrintWarning("Skipped %s: only English and French are supported", job.subtitle)
			continue
		}
		supported = append(supported, job)
	}
	return supported
}

// probeVideos leaves out the subtitles of videos that cannot be read.
func probeVideos(ctx context.Context, jobs []syncJob) ([]syncJob, map[string]videoInfo) {
	videos := map[string]videoInfo{}
	unreadable := map[string]bool{}
	var readable []syncJob
	for _, job := range jobs {
		if _, ok := videos[job.video]; !ok && !unreadable[job.video] {
			info, err := probeVideo(ctx, filepath.Join(config.WD, job.video), videoLang != "")
			if ctx.Err() != nil {
				return nil, nil
			}
			if err != nil {
				ui.PrintWarning("Skipped %s: %v", job.video, err)
				unreadable[job.video] = true
			} else {
				videos[job.video] = info
			}
		}
		if !unreadable[job.video] {
			readable = append(readable, job)
		}
	}
	return readable, videos
}

// withoutReplacements leaves out subtitles that would be saved in place of another one, such as fra in place of fre.
func withoutReplacements(jobs []syncJob, subtitleFiles []string) []syncJob {
	return slices.DeleteFunc(slices.Clone(jobs), func(job syncJob) bool {
		index := slices.IndexFunc(subtitleFiles, func(file string) bool {
			// Many file systems ignore case.
			return file != job.subtitle && strings.EqualFold(file, job.outFile())
		})
		if index >= 0 {
			ui.PrintWarning("Skipped %s: it would replace %s", job.subtitle, subtitleFiles[index])
		}
		return index >= 0
	})
}

// withSynchronizedReferences leaves out subtitles matched against ones that will not be synchronized after all.
func withSynchronizedReferences(jobs []syncJob) []syncJob {
	return slices.DeleteFunc(slices.Clone(jobs), func(job syncJob) bool {
		if job.reference.kind != referenceKindSynchronizedFile ||
			slices.ContainsFunc(jobs, func(other syncJob) bool { return other.outFile() == job.reference.file }) {
			return false
		}
		ui.PrintWarning("Skipped %s: %s will not be synchronized", job.subtitle, job.reference.file)
		return true
	})
}

// checkOutputs returns an error if two subtitles would be saved to the same file.
func checkOutputs(jobs []syncJob) error {
	subtitles := map[string]string{}
	for _, job := range jobs {
		if other, ok := subtitles[job.outFile()]; ok {
			return fmt.Errorf("both %s and %s would be saved as %s", other, job.subtitle, job.outFile())
		}
		subtitles[job.outFile()] = job.subtitle
	}
	return nil
}

// subtitleKind identifies subtitles of which each video has at most one.
type subtitleKind struct {
	language string
	forced   bool
}

func (k subtitleKind) String() string {
	if k.forced {
		return "forced " + displayLanguage(k.language)
	}
	return displayLanguage(k.language)
}

// unpairedSubtitles tells how many subtitles of a kind are left out, and how many videos have none.
type unpairedSubtitles struct {
	kind      subtitleKind
	subtitles int
	videos    int
}

type subtitleCandidate struct {
	subtitle media.Subtitle
	baseName string
	language string
}

func (c subtitleCandidate) kind() subtitleKind {
	return subtitleKind{
		language: normalizeLanguage(c.language),
		forced:   c.subtitle.Kind == media.SubtitleKindForced,
	}
}

// matchingSubtitles pairs subtitles with the video that they are named after. For each language, the other ones are paired
// in alphabetical order with the remaining videos, unless there are not as many of both as most pairs could be wrong.
func matchingSubtitles(videos []*media.File, subtitleFiles []string, extension string) ([]syncJob, []unpairedSubtitles) {
	videos = slices.Clone(videos)
	slices.SortStableFunc(videos, func(a, b *media.File) int {
		return strings.Compare(normalizeMatchName(a.Name()), normalizeMatchName(b.Name()))
	})
	videosByName := make(map[string][]int, len(videos))
	for index, video := range videos {
		name := normalizeMatchName(video.Name())
		videosByName[name] = append(videosByName[name], index)
	}

	candidatesByVideo := make([][]subtitleCandidate, len(videos))
	// Videos that have a subtitle named after them, and subtitles that are not named after a video.
	named := map[subtitleKind]map[int]bool{}
	unnamed := map[subtitleKind][]subtitleCandidate{}
	for _, file := range subtitleFiles {
		candidate, ok := parseSubtitleCandidate(filepath.Base(file), extension)
		if !ok {
			continue
		}

		kind := candidate.kind()
		indices := videosByName[normalizeMatchName(candidate.baseName)]
		if len(indices) == 0 {
			unnamed[kind] = append(unnamed[kind], candidate)
			continue
		}
		if named[kind] == nil {
			named[kind] = map[int]bool{}
		}
		for _, index := range indices {
			candidatesByVideo[index] = append(candidatesByVideo[index], candidate)
			named[kind][index] = true
		}
	}

	var unpaired []unpairedSubtitles
	for kind, candidates := range unnamed {
		var remaining []int
		for index := range videos {
			if !named[kind][index] {
				remaining = append(remaining, index)
			}
		}
		if len(candidates) != len(remaining) {
			unpaired = append(unpaired, unpairedSubtitles{kind: kind, subtitles: len(candidates), videos: len(remaining)})
			continue
		}

		slices.SortStableFunc(candidates, func(a, b subtitleCandidate) int {
			return strings.Compare(normalizeMatchName(a.baseName), normalizeMatchName(b.baseName))
		})
		for i, index := range remaining {
			candidatesByVideo[index] = append(candidatesByVideo[index], candidates[i])
		}
	}
	slices.SortFunc(unpaired, func(a, b unpairedSubtitles) int {
		return strings.Compare(a.kind.String(), b.kind.String())
	})

	var jobs []syncJob
	for index, video := range videos {
		candidates := candidatesByVideo[index]
		slices.SortFunc(candidates, func(a, b subtitleCandidate) int {
			return cmp.Or(
				strings.Compare(a.language, b.language),
				strings.Compare(strings.ToLower(a.subtitle.Name), strings.ToLower(b.subtitle.Name)),
			)
		})
		for _, candidate := range candidates {
			jobs = append(jobs, syncJob{
				video:    video.Basename(),
				subtitle: candidate.subtitle.Name,
				language: candidate.language,
				forced:   candidate.kind().forced,
			})
		}
	}
	return jobs, unpaired
}

func parseSubtitleCandidate(filename, extension string) (subtitleCandidate, bool) {
	extension = "." + strings.TrimPrefix(strings.ToLower(extension), ".")
	if !strings.EqualFold(filepath.Ext(filename), extension) {
		return subtitleCandidate{}, false
	}

	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	forced := strings.EqualFold(filepath.Ext(name), ".forced")
	if forced {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}

	languageStart := strings.LastIndex(name, ".")
	if languageStart < 0 {
		return subtitleCandidate{}, false
	}
	language := name[languageStart+1:]
	if len(language) != 3 {
		return subtitleCandidate{}, false
	}
	for _, char := range language {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') {
			return subtitleCandidate{}, false
		}
	}

	kind := media.SubtitleKindFull
	if forced {
		kind = media.SubtitleKindForced
	}
	return subtitleCandidate{
		subtitle: media.Subtitle{Kind: kind, Name: filename},
		baseName: name[:languageStart],
		language: strings.ToLower(language),
	}, true
}

func normalizeMatchName(name string) string {
	return util.RemoveDiacritics(strings.ToLower(name))
}

// source is a reference shared by several subtitles, to only read it once.
type source struct {
	syncer.Reference
	trackers []*progress.Tracker
}

type sourceKey struct {
	video  string
	stream int
	file   string
}

func (j syncJob) sourceKey() sourceKey {
	return sourceKey{video: j.video, stream: j.reference.stream, file: j.reference.file}
}

// output is a file being synchronized, which others may be matched against.
type output struct {
	done chan struct{}
	// Only set once done.
	err error
}

func (o *output) wait(ctx context.Context) error {
	select {
	case <-o.done:
		return o.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// newSource takes the outputs by filename.
func newSource(ctx context.Context, job syncJob, info videoInfo, modelPath string, outputs map[string]*output) *source {
	s := &source{}
	r := job.reference
	videoPath := filepath.Join(config.WD, job.video)

	switch r.kind {
	case referenceKindAudio:
		s.Reference = &syncer.AudioReference{
			ModelPath: modelPath,
			VideoPath: videoPath,
			Stream:    r.stream,
			Language:  r.language,
			Duration:  info.duration,
			OnProgress: func(p float64) {
				for _, tracker := range s.trackers {
					// Subtitles that needed fewer samples may already be done.
					if !tracker.IsDone() {
						// The last percent is for saving.
						tracker.SetValue(int64(p * 99))
					}
				}
			},
		}
	case referenceKindSubtitle:
		s.Reference = syncer.NewSubtitleReference(func() (aligner.Track, error) {
			return syncer.ReadSubtitleStream(ctx, videoPath, r.stream, r.language)
		})
	case referenceKindSynchronizedFile:
		s.Reference = syncer.NewSubtitleReference(func() (aligner.Track, error) {
			if err := outputs[r.file].wait(ctx); err != nil {
				if ctx.Err() != nil {
					return aligner.Track{}, err
				}
				// The cause is already reported for that file.
				return aligner.Track{}, fmt.Errorf("%s was not synchronized", r.file)
			}
			return syncer.ReadSubtitleFile(filepath.Join(config.WD, r.file), r.language)
		})
	default:
		s.Reference = syncer.NewSubtitleReference(func() (aligner.Track, error) {
			return syncer.ReadSubtitleFile(filepath.Join(config.WD, r.file), r.language)
		})
	}
	return s
}

// process requires subtitles to come after the ones they are matched against. As tasks start in order,
// waiting for these cannot block all of them.
func process(ctx context.Context, out io.Writer, jobs []syncJob, videos map[string]videoInfo, modelPath string) error {
	names := make([]string, len(jobs))
	trackers := make([]*progress.Tracker, len(jobs))
	sources := map[sourceKey]*source{}
	outputs := make(map[string]*output, len(jobs))
	for i, job := range jobs {
		names[i] = job.outFile()
		outputs[names[i]] = &output{done: make(chan struct{})}
		trackers[i] = &progress.Tracker{DeferStart: true, Total: 100}

		key := job.sourceKey()
		if sources[key] == nil {
			sources[key] = newSource(ctx, job, videos[job.video], modelPath, outputs)
		}
		sources[key].trackers = append(sources[key].trackers, trackers[i])
	}

	padder := str.NewPadder(names)
	errs := make([]error, len(jobs))
	err := cmdutil.RunWithProgress(out, len(jobs), maxParallel, func(eg *cmdutil.Group, pw progress.Writer) {
		for i, job := range jobs {
			trackers[i].Message = fmt.Sprintf("%s%*s", names[i], padder.PaddingLength(names[i], 1), " ")
			pw.AppendTracker(trackers[i])

			eg.Go(func() error {
				errs[i] = syncer.
					New(job.subtitle, job.language, sources[job.sourceKey()], names[i]).
					SetOutput(out).
					SetTracker(trackers[i]).
					Run(ctx)
				outputs[names[i]].err = errs[i]
				close(outputs[names[i]].done)
				// Reported at the end, to not only show the first failure.
				return nil
			})
		}
	})
	return errors.Join(append(errs, err)...)
}

// prepareModel offers to download the speech model if it is needed. If the user declines, ok is false.
func prepareModel(ctx context.Context, out io.Writer, p prompt.Prompter, jobs []syncJob) (path string, ok bool, err error) {
	if !slices.ContainsFunc(jobs, func(j syncJob) bool { return j.reference.kind == referenceKindAudio }) {
		return "", true, nil
	}
	if _, err := exec.LookPath(cmdutil.CommandParakeet); err != nil {
		return "", false, fmt.Errorf("command not found: %s, which is part of whisper.cpp", cmdutil.CommandParakeet)
	}

	path, exists, err := parakeet.ModelPath()
	if err != nil || exists {
		return path, exists, err
	}

	model := parakeet.DefaultModel
	shouldDownload, err := p.Confirm(fmt.Sprintf("Download the speech model (%d MB)?", model.Size/1_000_000), true)
	if err != nil || !shouldDownload {
		return "", false, err
	}

	err = cmdutil.RunWithProgress(out, 1, 1, func(eg *cmdutil.Group, pw progress.Writer) {
		tracker := &progress.Tracker{Message: filepath.Base(path) + " ", Total: model.Size}
		pw.AppendTracker(tracker)
		eg.Go(func() error {
			if err := model.Download(ctx, path, tracker.SetValue); err != nil {
				tracker.MarkAsErrored()
				return err
			}
			tracker.MarkAsDone()
			return nil
		})
	})
	return path, err == nil, err
}

func outputSubtitleName(video, language string, forced bool) string {
	name := strings.TrimSuffix(video, filepath.Ext(video))
	if language != "" {
		name += "." + language
	}
	if forced {
		name += ".forced"
	}
	return name + ".srt"
}

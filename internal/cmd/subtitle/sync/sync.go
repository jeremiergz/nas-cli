package sync

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/syncer"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	syncDesc          = "Synchronize subtitle using SubSync tool"
	dryRun            bool
	maxParallel       int
	streamLang        string
	streamType        string
	subtitleExtension string
	subtitleLang      string
	videoExtensions   []string
	videoLang         string
	yes               bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "sync <directory>",
		Aliases: []string{"sc"},
		Short:   syncDesc,
		Long:    syncDesc + ".",
		Args:    cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if cmdutil.DebugMode {
				fmt.Fprintf(cmd.OutOrStdout(), "%s PreRunE\n", cmd.CommandPath())
			}

			_, err := exec.LookPath(cmdutil.CommandSubsync)
			if err != nil {
				return fmt.Errorf("command not found: %s", cmdutil.CommandSubsync)
			}

			_, err = exec.LookPath(cmdutil.CommandFFprobe)
			if err != nil {
				return fmt.Errorf("command not found: %s", cmdutil.CommandFFprobe)
			}

			selectedDir := "."
			if len(args) > 0 {
				selectedDir = args[0]
			}

			err = fsutil.InitializeWorkingDir(selectedDir)
			if err != nil {
				return err
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			subtitleFiles, err := fsutil.List(config.WD, []string{subtitleExtension}, nil, false)
			if err != nil {
				return err
			}
			if len(subtitleFiles) == 0 {
				pterm.Success.Println("No subtitle file to process")
				return nil
			}

			videoFiles, err := media.Files(config.WD, videoExtensions, false)
			if err != nil {
				return err
			}
			if len(videoFiles) == 0 {
				pterm.Success.Println("No video file to process")
				return nil
			}

			sort.Slice(videoFiles, func(i, j int) bool {
				return strings.ToLower(videoFiles[i].Basename()) < strings.ToLower(videoFiles[j].Basename())
			})
			jobs, ambiguousSubtitles := matchingSubtitles(videoFiles, subtitleFiles, subtitleExtension)
			for _, subtitle := range ambiguousSubtitles {
				fmt.Fprintf(out, "Warning: skipped subtitle %s because multiple videos share its season and episode number.\n", subtitle)
			}
			if len(jobs) == 0 {
				pterm.Success.Println("No matching subtitle file to process")
				return nil
			}

			displayList(out, config.WD, jobs)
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

			shouldProcess, err := p.Confirm("Process?", true)
			if err != nil {
				return nil
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			err = process(cmd.Context(), out, jobs)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().IntVarP(&maxParallel, "max-parallel", "p", 0, "maximum number of parallel processes. 0 means no limit")
	cmd.Flags().StringVar(&streamLang, "stream", "", "reference stream ISO 639-3 language code (defaults to the subtitle language when known)")
	cmd.Flags().StringVar(&streamType, "stream-type", "audio", "reference stream type (audio|sub)")
	cmd.Flags().StringVar(&subtitleExtension, "sub-ext", util.AcceptedSubtitleExtension, "filter subtitles by extension")
	cmd.Flags().StringVar(&subtitleLang, "sub-lang", "", "subtitle ISO 639-3 language code (defaults to the subtitle filename)")
	cmd.Flags().StringArrayVarP(&videoExtensions, "video-ext", "e", util.AcceptedVideoExtensions, "filter video files by extension")
	cmd.Flags().StringVar(&videoLang, "video-lang", "", "reference stream ISO 639-3 language code (defaults to stream metadata)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")

	return cmd
}

func displayList(out io.Writer, wd string, jobs []syncJob) {
	lw := cmdutil.NewListWriter()
	lw.AppendItem(wd)
	for index, job := range jobs {
		lw.Indent()
		lw.AppendItem(index + 1)

		lw.Indent()
		lw.AppendItem(job.subtitle)
		lw.AppendItem(job.video)

		lw.UnIndentAll()
	}
	fmt.Fprintln(out, lw.Render())
}

type syncJob struct {
	video    string
	subtitle string
	forced   bool
}

type referenceStreamKey struct {
	video    string
	language string
}

type episodeNumber struct {
	season  int
	episode int
}

type subtitleCandidate struct {
	subtitle media.Subtitle
	baseName string
	language string
}

var episodeNumberRegexps = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})\s*e(\d{1,4})(?:[^0-9]|$)`),
	regexp.MustCompile(`(?i)(?:^|[^0-9])(\d{1,2})x(\d{1,4})(?:[^0-9]|$)`),
}

func matchingSubtitles(videos []*media.File, subtitleFiles []string, extension string) ([]syncJob, []string) {
	var jobs []syncJob
	var ambiguousSubtitles []string
	subtitlesByVideo := make([]map[string][]media.Subtitle, len(videos))
	videosByName := make(map[string][]int, len(videos))
	videosByEpisode := make(map[episodeNumber][]int, len(videos))

	for index, video := range videos {
		videosByName[normalizeMatchName(video.Name())] = append(videosByName[normalizeMatchName(video.Name())], index)
		if episode, ok := episodeNumberFromName(video.Name()); ok {
			videosByEpisode[episode] = append(videosByEpisode[episode], index)
		}
	}

	for _, file := range subtitleFiles {
		candidate, ok := parseSubtitleCandidate(filepath.Base(file), extension)
		if !ok {
			continue
		}

		videoIndices := videosByName[normalizeMatchName(candidate.baseName)]
		if len(videoIndices) == 0 {
			episode, ok := episodeNumberFromName(candidate.baseName)
			if !ok {
				continue
			}
			videoIndices = videosByEpisode[episode]
			if len(videoIndices) > 1 {
				ambiguousSubtitles = append(ambiguousSubtitles, candidate.subtitle.Name)
				continue
			}
			if len(videoIndices) == 0 {
				continue
			}
		}

		for _, videoIndex := range videoIndices {
			if subtitlesByVideo[videoIndex] == nil {
				subtitlesByVideo[videoIndex] = make(map[string][]media.Subtitle)
			}
			subtitlesByVideo[videoIndex][candidate.language] = append(
				subtitlesByVideo[videoIndex][candidate.language],
				candidate.subtitle,
			)
		}
	}

	for videoIndex, video := range videos {
		subtitlesByLanguage := subtitlesByVideo[videoIndex]
		languages := make([]string, 0, len(subtitlesByLanguage))
		for language := range subtitlesByLanguage {
			languages = append(languages, language)
		}
		sort.Strings(languages)

		for _, language := range languages {
			subtitles := subtitlesByLanguage[language]
			sort.Slice(subtitles, func(i, j int) bool {
				return strings.ToLower(subtitles[i].Name) < strings.ToLower(subtitles[j].Name)
			})
			for _, subtitle := range subtitles {
				jobs = append(jobs, syncJob{
					video:    video.Basename(),
					subtitle: subtitle.Name,
					forced:   subtitle.Kind == media.SubtitleKindForced,
				})
			}
		}
	}
	return jobs, ambiguousSubtitles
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

func episodeNumberFromName(name string) (episodeNumber, bool) {
	for _, pattern := range episodeNumberRegexps {
		matches := pattern.FindStringSubmatch(name)
		if len(matches) != 3 {
			continue
		}

		season, err := strconv.Atoi(matches[1])
		if err != nil {
			continue
		}
		episode, err := strconv.Atoi(matches[2])
		if err != nil {
			continue
		}
		return episodeNumber{season: season, episode: episode}, true
	}
	return episodeNumber{}, false
}

func normalizeMatchName(name string) string {
	return util.RemoveDiacritics(strings.ToLower(name))
}

func process(ctx context.Context, out io.Writer, jobs []syncJob) error {
	videoFiles := make([]string, len(jobs))
	streams := make([]referenceStream, len(jobs))
	streamsByVideoAndLanguage := make(map[referenceStreamKey]referenceStream)
	for i, job := range jobs {
		videoFiles[i] = job.video
		subLang := languageForSubtitle(job.subtitle, subtitleLang)
		language := streamLang
		if language == "" {
			language = subLang
		}

		key := referenceStreamKey{
			video:    job.video,
			language: language,
		}
		stream, ok := streamsByVideoAndLanguage[key]
		if !ok {
			videoPath := filepath.Join(config.WD, job.video)
			var err error
			stream, err = probeReferenceStream(ctx, videoPath, streamType, language)
			if err != nil {
				if streamLang == "" && language != "" {
					return fmt.Errorf("failed to select a %s reference stream matching subtitle language %q for %s; specify --stream if the desired stream has language metadata, or correct the reference stream language tags: %w", streamType, language, job.video, err)
				}
				return fmt.Errorf("failed to select reference stream for %s: %w", job.video, err)
			}
			streamsByVideoAndLanguage[key] = stream
			if streamLang == "" && language == "" {
				fmt.Fprintf(out, "Warning: could not infer a reference stream language from %s; using the default %s stream.\n", job.subtitle, streamType)
			}
		}
		streams[i] = stream
	}

	pw := cmdutil.NewProgressWriter(out, len(jobs))

	eg, _ := errgroup.WithContext(ctx)
	eg.SetLimit(cmdutil.MaxConcurrentGoroutines)
	if maxParallel > 0 {
		eg.SetLimit(maxParallel)
	}

	padder := str.NewPadder(videoFiles)

	for index, job := range jobs {
		eg.Go(func() error {
			subLang := languageForSubtitle(job.subtitle, subtitleLang)
			paddingLength := padder.PaddingLength(job.video, 12)
			tracker := &progress.Tracker{
				DeferStart: true,
				Message:    fmt.Sprintf("%s%*s", job.video, paddingLength, " "),
				Total:      100,
			}
			pw.AppendTracker(tracker)

			s := syncer.
				New(
					job.video,
					normalizeSubsyncLanguage(firstNonEmpty(videoLang, streams[index].language)),
					job.subtitle,
					subLang,
					streams[index].index+1,
					outputSubtitleName(job.video, subLang, job.forced),
				).
				SetOutput(out).
				SetTracker(tracker)
			return s.Run(ctx)
		})
	}
	if err := eg.Wait(); err != nil {
		return err
	}

	for pw.IsRenderInProgress() {
		if pw.LengthActive() == 0 {
			pw.Stop()
		}
		time.Sleep(100 * time.Millisecond)
	}

	return nil
}

func languageForSubtitle(subtitle, override string) string {
	if override != "" {
		return normalizeSubsyncLanguage(override)
	}

	name := strings.TrimSuffix(filepath.Base(subtitle), filepath.Ext(subtitle))
	if strings.EqualFold(filepath.Ext(name), ".forced") {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}

	languageStart := strings.LastIndex(name, ".")
	if languageStart < 0 {
		return ""
	}

	language := name[languageStart+1:]
	if len(language) != 3 {
		return ""
	}
	for _, char := range language {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') {
			return ""
		}
	}

	return normalizeSubsyncLanguage(language)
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func normalizeSubsyncLanguage(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "fra" || language == "fr" {
		return "fre"
	}
	return language
}

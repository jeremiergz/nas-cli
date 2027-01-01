package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/extract/internal/extractor"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	extractDesc = "Extract subtitle files"
	dryRun      bool
	maxParallel int
	yes         bool
)

type mkvEntry struct {
	file     string
	streams  []extractor.SubtitleStream
	skipped  []extractor.SubtitleStream // Made of images, which cannot become text.
	duration int64                      // Nanoseconds, from mkvmerge container properties.
}

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "extract [directory]",
		Aliases: []string{"ex"},
		Short:   extractDesc,
		Long: extractDesc + `.

Subtitles of MKV files are saved as <name>.<language>.srt, or <name>.<language>.forced.srt for forced ones. A number is
added when there are several in the same language. Existing files are kept as _<name>.bak.

Those made of images, such as PGS, cannot become text and are skipped.`,
		Example: `  nas subtitle extract ~/Downloads
  nas subtitle extract --dry-run`,
		Args: cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			for _, c := range []string{cmdutil.CommandFFmpeg, cmdutil.CommandMKVMerge} {
				if _, err := exec.LookPath(c); err != nil {
					return fmt.Errorf("command not found: %s", c)
				}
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

			mkvFiles, err := fsutil.List(config.WD, []string{util.ExtensionMKV}, nil, false)
			if err != nil {
				return err
			}
			if len(mkvFiles) == 0 {
				ui.PrintSuccess("No video to extract subtitles from")
				return nil
			}

			util.SortAlphabetically(mkvFiles)

			var entries []mkvEntry
			for _, f := range mkvFiles {
				entry, err := probeSubtitles(ctx, f)
				if err != nil {
					return err
				}
				if len(entry.streams)+len(entry.skipped) > 0 {
					entries = append(entries, entry)
				}
			}

			if len(entries) == 0 {
				ui.PrintSuccess("No subtitle to extract")
				return nil
			}

			displayList(out, config.WD, entries)
			entries = slices.DeleteFunc(entries, func(e mkvEntry) bool { return len(e.streams) == 0 })
			if dryRun || len(entries) == 0 {
				return nil
			}

			var p prompt.Prompter
			if yes {
				p = prompt.NewAuto()
			} else {
				p = prompt.NewInteractive()
			}

			fmt.Fprintln(out)

			subtitlesCount := lo.SumBy(entries, func(e mkvEntry) int { return len(e.streams) })
			shouldProcess, err := p.Confirm(fmt.Sprintf("Extract %s from %s?",
				ui.Count(subtitlesCount, "subtitle"), ui.Count(len(entries), "video")), true)
			if err != nil {
				return err
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			err = process(ctx, out, entries)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().IntVarP(&maxParallel, "max-parallel", "p", runtime.NumCPU(), "maximum number of parallel processes. 0 means --max-concurrent-threads")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")

	return cmd
}

func displayList(out io.Writer, wd string, entries []mkvEntry) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(wd, ui.Count(len(entries), "video")))

	lw.Indent()
	for _, e := range entries {
		lw.AppendItem(ui.IconVideo.Title(e.file))

		outFiles := extractor.OutputFilenames(e.file, e.streams)
		width := ui.MaxWidth(outFiles)
		lw.Indent()
		for i, s := range e.streams {
			lw.AppendItem(ui.IconSubtitleFile.Label(ui.Flag(s.Lang)+" "+ui.Pad(outFiles[i], width)) +
				ui.Origin(ui.IconSubtitle.Label(describeStream(s))))
			if path := filepath.Join(wd, outFiles[i]); fsutil.Exists(path) {
				lw.Indent()
				lw.AppendItem(ui.IconWarning.Label(pterm.Yellow("already exists, will be kept as " + filepath.Base(fsutil.BackupPath(path)))))
				lw.UnIndent()
			}
		}
		for _, s := range e.skipped {
			lw.AppendItem(ui.IconWarning.Label(ui.Flag(s.Lang) + " " + pterm.Yellow("skipped, made of images") +
				ui.Origin(ui.IconSubtitle.Label(describeStream(s)))))
		}
		lw.UnIndent()
	}
	fmt.Fprintln(out, lw.Render())
}

func describeStream(s extractor.SubtitleStream) string {
	details := []string{fmt.Sprintf("#%d", s.SubtitleIndex+1), s.CodecName, s.Encoding}
	if s.Forced {
		details = append(details, "forced")
	}
	return ui.Details(lo.Compact(append(details, s.Title))...)
}

// Extracts subtitles from MKV files using ffmpeg.
func process(ctx context.Context, w io.Writer, entries []mkvEntry) error {
	padder := str.NewPadder(lo.Map(entries, func(e mkvEntry, _ int) string { return e.file }))

	return cmdutil.RunWithProgress(w, len(entries), maxParallel, func(eg *cmdutil.Group, pw progress.Writer) {
		for _, entry := range entries {
			eg.Go(func() error {
				paddingLength := padder.PaddingLength(entry.file, 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", entry.file, paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				ex := extractor.
					New(entry.file, entry.streams, entry.duration).
					SetOutput(w).
					SetTracker(tracker)
				return ex.Run(ctx)
			})
		}
	})
}

type mkvIdentification struct {
	Container *mkvContainer `json:"container,omitempty"`
	Tracks    []*mkvTrack   `json:"tracks"`
}

type mkvContainer struct {
	Properties *mkvContainerProperties `json:"properties,omitempty"`
}

type mkvContainerProperties struct {
	Duration int64 `json:"duration,omitempty"` // nanoseconds
}

type mkvTrack struct {
	Codec      string              `json:"codec"`
	Properties *mkvTrackProperties `json:"properties,omitempty"`
	Type       string              `json:"type"`
}

type mkvTrackProperties struct {
	CodecID     string `json:"codec_id,omitempty"`
	Encoding    string `json:"encoding,omitempty"`
	ForcedTrack bool   `json:"forced_track"`
	Language    string `json:"language,omitempty"`
	TrackName   string `json:"track_name,omitempty"`
}

// Codec IDs of the subtitles made of images: Blu-ray, DVD and TV.
var imageCodecIDs = []string{"S_HDMV/PGS", "S_VOBSUB", "S_DVBSUB"}

// probeSubtitles returns all subtitle streams (including forced) found in the given file of the working directory,
// along with its duration (0 if unavailable).
func probeSubtitles(ctx context.Context, file string) (mkvEntry, error) {
	entry := mkvEntry{file: file}
	filePath := filepath.Join(config.WD, file)
	args := []string{
		"--identification-format", "json",
		"--identify",
		filePath,
	}

	out := new(cmdutil.SyncBuffer)
	identify := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, args...)
	identify.Stdout = out
	if _, err := cmdutil.MKVToolNixWarnings(ctx, identify.Run(), out); err != nil {
		return entry, fmt.Errorf("mkvmerge identify failed on %s: %w", filePath, err)
	}

	var result mkvIdentification
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
		return entry, fmt.Errorf("failed to parse mkvmerge output: %w", err)
	}

	if result.Container != nil && result.Container.Properties != nil {
		entry.duration = result.Container.Properties.Duration
	}

	subtitleIndex := 0
	for _, track := range result.Tracks {
		if track.Type != "subtitles" {
			continue
		}
		isForced := track.Properties.ForcedTrack ||
			strings.Contains(strings.ToLower(track.Properties.TrackName), "forc")
		lang := track.Properties.Language
		if lang == "" {
			lang = "und"
		}
		stream := extractor.SubtitleStream{
			CodecName:     track.Codec,
			Encoding:      track.Properties.Encoding,
			Forced:        isForced,
			Lang:          lang,
			SubtitleIndex: subtitleIndex,
			Title:         track.Properties.TrackName,
		}
		if slices.Contains(imageCodecIDs, track.Properties.CodecID) {
			entry.skipped = append(entry.skipped, stream)
		} else {
			entry.streams = append(entry.streams, stream)
		}
		subtitleIndex++
	}

	return entry, nil
}

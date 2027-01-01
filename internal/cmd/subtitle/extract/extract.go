package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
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
	duration int64 // Nanoseconds, from mkvmerge container properties.
}

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "extract <directory>",
		Aliases: []string{"ex"},
		Short:   extractDesc,
		Long:    extractDesc + ".",
		Args:    cobra.MaximumNArgs(1),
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
				streams, durationNS, err := probeSubtitles(ctx, filepath.Join(config.WD, f))
				if err != nil {
					return err
				}
				if len(streams) > 0 {
					entries = append(entries, mkvEntry{file: f, streams: streams, duration: durationNS})
				}
			}

			if len(entries) == 0 {
				ui.PrintSuccess("No subtitle to extract")
				return nil
			}

			displayList(out, config.WD, entries)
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

		outFiles := lo.Map(e.streams, func(s extractor.SubtitleStream, _ int) string {
			return extractor.OutputFilename(e.file, s.Lang, s.Forced)
		})
		width := ui.MaxWidth(outFiles)
		lw.Indent()
		for i, s := range e.streams {
			details := []string{fmt.Sprintf("#%d", s.SubtitleIndex+1), s.CodecName, s.Encoding}
			if s.Forced {
				details = append(details, "forced")
			}
			if s.Title != "" {
				details = append(details, s.Title)
			}
			lw.AppendItem(ui.IconSubtitleFile.Label(ui.Flag(s.Lang)+" "+ui.Pad(outFiles[i], width)) +
				ui.Origin(ui.IconSubtitle.Label(ui.Details(lo.Compact(details)...))))
		}
		lw.UnIndent()
	}
	fmt.Fprintln(out, lw.Render())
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
	Encoding    string `json:"encoding,omitempty"`
	ForcedTrack bool   `json:"forced_track"`
	Language    string `json:"language,omitempty"`
	TrackName   string `json:"track_name,omitempty"`
}

// probeSubtitles returns all subtitle streams (including forced) found in the given file,
// along with the container duration in nanoseconds (0 if unavailable).
func probeSubtitles(ctx context.Context, filePath string) ([]extractor.SubtitleStream, int64, error) {
	args := []string{
		"--identification-format", "json",
		"--identify",
		filePath,
	}

	out := new(cmdutil.SyncBuffer)
	identify := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, args...)
	identify.Stdout = out
	if _, err := cmdutil.MKVToolNixWarnings(ctx, identify.Run(), out); err != nil {
		return nil, 0, fmt.Errorf("mkvmerge identify failed on %s: %w", filePath, err)
	}

	var result mkvIdentification
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
		return nil, 0, fmt.Errorf("failed to parse mkvmerge output: %w", err)
	}

	var durationNS int64
	if result.Container != nil && result.Container.Properties != nil {
		durationNS = result.Container.Properties.Duration
	}

	var streams []extractor.SubtitleStream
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
		streams = append(streams, extractor.SubtitleStream{
			CodecName:     track.Codec,
			Encoding:      track.Properties.Encoding,
			Forced:        isForced,
			Lang:          lang,
			SubtitleIndex: subtitleIndex,
			Title:         track.Properties.TrackName,
		})
		subtitleIndex++
	}

	return streams, durationNS, nil
}

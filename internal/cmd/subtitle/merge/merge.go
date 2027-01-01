package merge

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/cleaner"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/merge/internal/merger"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	mergeDesc         = "Merge tracks using MKVMerge tool"
	cleanFirst        bool
	delete            bool
	dryRun            bool
	maxParallel       int
	subtitleExtension string
	subtitleLanguages []string
	videoExtensions   []string
	yes               bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "merge [directory]",
		Aliases: []string{"mrg"},
		Short:   mergeDesc,
		Long: mergeDesc + `.

Subtitles are the <name>.<language>.srt and <name>.<language>.forced.srt files next to a video, where the language is a
3-letter code. They replace those of the video in the same language, and image subtitles (PGS) are removed.

The result is always an MKV file. The original files are kept as _<name>.bak unless --delete is set.`,
		Example: `  nas subtitle merge ~/Downloads
  nas subtitle merge --clean --delete
  nas subtitle merge --language eng --language fre`,
		Args: cobra.MaximumNArgs(1),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			_, err := exec.LookPath(cmdutil.CommandMKVMerge)
			if err != nil {
				return fmt.Errorf("command not found: %s", cmdutil.CommandMKVMerge)
			}

			selectedDir := "."
			if len(args) > 0 {
				selectedDir = args[0]
			}

			if cleanFirst && !strings.EqualFold(strings.TrimPrefix(subtitleExtension, "."), util.AcceptedSubtitleExtension) {
				return fmt.Errorf("--clean only supports %s subtitles", util.AcceptedSubtitleExtension)
			}

			return fsutil.InitializeWorkingDir(selectedDir)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			files, err := media.Files(config.WD, videoExtensions, false)
			if err != nil {
				return err
			}

			if len(files) == 0 {
				ui.PrintSuccess("No video to merge subtitles into")
				return nil
			}

			files = slices.DeleteFunc(files, func(f *media.File) bool { return len(selectedSubtitles(f)) == 0 })
			if len(files) == 0 {
				ui.PrintSuccess("No subtitle to merge")
				return nil
			}

			print(out, files)
			if err := checkOutputs(files); err != nil {
				return err
			}
			if dryRun {
				return nil
			}

			fmt.Fprintln(out)

			var p prompt.Prompter
			if yes {
				p = prompt.NewAuto()
			} else {
				p = prompt.NewInteractive()
			}

			subtitlesCount := lo.SumBy(files, func(f *media.File) int { return len(subtitleFileNames(selectedSubtitles(f))) })
			shouldProcess, err := p.Confirm(
				fmt.Sprintf("Merge %s into %s?",
					ui.Count(subtitlesCount, "subtitle"), ui.Count(len(files), "video")),
				true,
			)
			if err != nil {
				return err
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			err = process(cmd.Context(), out, files, !delete)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVarP(&cleanFirst, "clean", "c", false, "clean subtitle files before merging")
	cmd.Flags().BoolVarP(&delete, "delete", "d", false, "delete original files")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().IntVarP(&maxParallel, "max-parallel", "p", runtime.NumCPU(), "maximum number of parallel processes. 0 means --max-concurrent-threads")
	cmd.Flags().StringArrayVarP(&subtitleLanguages, "language", "l", nil, "language tracks to merge (default all)")
	cmd.Flags().StringVar(&subtitleExtension, "sub-ext", util.AcceptedSubtitleExtension, "filter subtitles by extension")
	cmd.Flags().StringArrayVarP(&videoExtensions, "video-ext", "e", util.AcceptedVideoExtensions, "filter video files by extension")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")

	return cmd
}

// checkOutputs returns an error if videos that only differ by their extension would be saved as the same file.
func checkOutputs(files []*media.File) error {
	sources := map[string]string{}
	for _, file := range files {
		outputName := filepath.Base(merger.OutputPath(file.FilePath()))
		// Names that only differ by their case are the same file on some systems.
		key := strings.ToLower(outputName)
		if other, ok := sources[key]; ok {
			return fmt.Errorf("%s and %s would both be saved as %s", other, file.Basename(), outputName)
		}
		sources[key] = file.Basename()
	}
	return nil
}

// Prints given files and their subtitles as a tree.
func print(w io.Writer, files []*media.File) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(config.WD, ui.Count(len(files), "video")))

	lw.Indent()
	for _, file := range files {
		title := ui.IconVideo.Title(file.Basename())
		if outputName := filepath.Base(merger.OutputPath(file.FilePath())); outputName != file.Basename() {
			title += ui.Destination(outputName)
		}
		lw.AppendItem(title)

		lw.Indent()
		for _, name := range subtitleFileNames(selectedSubtitles(file)) {
			lw.AppendItem(ui.SubtitleFile(name))
		}
		lw.UnIndent()
	}

	fmt.Fprintln(w, lw.Render())
}

// Merges language tracks into one video file.
// If --clean is set, each file's associated subtitle files are cleaned just before they are merged.
func process(ctx context.Context, w io.Writer, files []*media.File, keepOriginal bool) error {
	// Pre-count trackers: one merge tracker per file + one clean tracker per subtitle (if cleanFirst).
	totalTrackers := len(files)
	allFileNames := lo.Map(files, func(file *media.File, _ int) string { return file.Basename() })
	if cleanFirst {
		for _, file := range files {
			names := subtitleFileNames(selectedSubtitles(file))
			totalTrackers += len(names)
			allFileNames = append(allFileNames, names...)
		}
	}

	padder := str.NewPadder(allFileNames)

	return cmdutil.RunWithProgress(w, totalTrackers, maxParallel, func(eg *cmdutil.Group, pw progress.Writer) {
		for _, file := range files {
			eg.Go(func() error {
				// Clean each subtitle sequentially, then merge.
				if cleanFirst {
					for _, subtitleName := range subtitleFileNames(selectedSubtitles(file)) {
						paddingLength := padder.PaddingLength(subtitleName, 1)
						tracker := &progress.Tracker{
							DeferStart: true,
							Message:    fmt.Sprintf("%s%*s", subtitleName, paddingLength, " "),
							Total:      100,
						}
						pw.AppendTracker(tracker)

						subtitlePath := filepath.Join(filepath.Dir(file.FilePath()), subtitleName)
						c := cleaner.
							New(subtitlePath, keepOriginal).
							SetOutput(w).
							SetTracker(tracker)
						if err := c.Run(ctx); err != nil {
							return err
						}
					}
				}

				paddingLength := padder.PaddingLength(file.Basename(), 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", file.Basename(), paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				m := merger.
					New(file, selectedSubtitles(file), keepOriginal).
					SetOutput(w).
					SetTracker(tracker)
				return m.Run(ctx)
			})
		}
	})
}

// selectedSubtitles returns the subtitles of given file that match the --language and --sub-ext flags.
func selectedSubtitles(file *media.File) map[string][]media.Subtitle {
	return file.SubtitlesWithExtension(subtitleExtension, subtitleLanguages...)
}

// subtitleFileNames extracts all filenames from a Subtitles map.
func subtitleFileNames(subtitles map[string][]media.Subtitle) []string {
	var names []string
	for _, lang := range slices.Sorted(maps.Keys(subtitles)) {
		for _, sub := range subtitles[lang] {
			names = append(names, sub.Name)
		}
	}
	return names
}

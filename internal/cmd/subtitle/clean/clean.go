package clean

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/cleaner"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	cleanDesc = "Clean subtitle files"
	delete    bool
	dryRun    bool
	yes       bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "clean [directory]",
		Aliases: []string{"cl"},
		Short:   cleanDesc,
		Long: cleanDesc + `.

Descriptions of sounds, speaker names, lyrics marked as music and formatting other than italics are removed from .srt
files, including those in subdirectories. The original files are kept as _<name>.bak unless --delete is set.`,
		Example: `  nas subtitle clean ~/Downloads
  nas subtitle clean --dry-run`,
		Args: cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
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

			subtitleFiles, err := fsutil.List(config.WD, []string{"srt"}, nil, true)
			if err != nil {
				return err
			}

			if len(subtitleFiles) == 0 {
				ui.PrintSuccess("No subtitle to clean")
				return nil
			}

			PrintSubtitles(out, subtitleFiles)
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

			shouldProcess, err := p.Confirm(
				fmt.Sprintf("Clean %s?", ui.Count(len(subtitleFiles), "subtitle")),
				true,
			)
			if err != nil {
				return err
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			err = process(cmd.Context(), out, subtitleFiles, !delete)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVarP(&delete, "delete", "d", false, "delete original files")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")

	return cmd
}

// Prints given subtitles as a tree.
func PrintSubtitles(w io.Writer, files []string) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(config.WD, ui.Count(len(files), "subtitle")))

	lw.Indent()
	for _, file := range files {
		lw.AppendItem(ui.SubtitleFile(file))
	}

	fmt.Fprintln(w, lw.Render())
}

// Cleans subtitle files by applying the following transformations:
//   - Merge duplicate timestamps
func process(ctx context.Context, w io.Writer, subtitleFiles []string, keepOriginal bool) error {
	padder := str.NewPadder(subtitleFiles)

	err := cmdutil.RunWithProgress(w, len(subtitleFiles), runtime.NumCPU(), func(eg *cmdutil.Group, pw progress.Writer) {
		for _, subtitleFile := range subtitleFiles {
			eg.Go(func() error {
				subtitleFilePath := filepath.Join(config.WD, subtitleFile)
				paddingLength := padder.PaddingLength(subtitleFile, 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", subtitleFile, paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				c := cleaner.New(subtitleFilePath, keepOriginal).
					SetOutput(w).
					SetTracker(tracker)
				return c.Run(ctx)
			})
		}
	})
	if err != nil {
		return fmt.Errorf("failed to clean subtitle files: %w", err)
	}

	return nil
}

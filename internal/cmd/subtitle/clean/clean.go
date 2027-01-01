package clean

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"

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
files, including those in subdirectories. What was removed from each file is shown at the end. The original files are
kept as _<name>.bak unless --delete is set.`,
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

// result is what was done to a file.
type result struct {
	file   string
	report cleaner.Report
}

// process cleans subtitle files, and prints a report about those that did not fail.
func process(ctx context.Context, w io.Writer, subtitleFiles []string, keepOriginal bool) error {
	padder := str.NewPadder(subtitleFiles)
	results := make([]*result, len(subtitleFiles))

	err := cmdutil.RunWithProgress(w, len(subtitleFiles), runtime.NumCPU(), func(eg *cmdutil.Group, pw progress.Writer) {
		for i, subtitleFile := range subtitleFiles {
			eg.Go(func() error {
				subtitleFilePath := filepath.Join(config.WD, subtitleFile)
				paddingLength := padder.PaddingLength(subtitleFile, 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", subtitleFile, paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				c := cleaner.New(subtitleFilePath, keepOriginal)
				c.SetOutput(w).SetTracker(tracker)
				if err := c.Run(ctx); err != nil {
					return fmt.Errorf("%s: %w", subtitleFile, err)
				}
				results[i] = &result{file: subtitleFile, report: c.Report()}
				return nil
			})
		}
	})

	results = slices.DeleteFunc(results, func(r *result) bool { return r == nil })
	if len(results) > 0 {
		fmt.Fprintln(w)
		printResults(w, results)
	}

	if err != nil {
		return fmt.Errorf("failed to clean subtitle files: %w", err)
	}

	return nil
}

// printResults prints what was done to each file as a tree.
func printResults(w io.Writer, results []*result) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(config.WD, ui.Count(len(results), "subtitle")+" cleaned"))

	lw.Indent()
	for _, r := range results {
		lw.AppendItem(ui.SubtitleFile(r.file) + "  " + ui.Details(changes(r.report)...))
		if found := findings(r.report); len(found) > 0 {
			lw.Indent()
			lw.AppendItem(ui.Details(found...))
			lw.UnIndent()
		}
	}

	fmt.Fprintln(w, lw.Render())
}

// changes tells how many cues are different.
func changes(r cleaner.Report) []string {
	details := []string{ui.Count(r.Cues, "cue")}
	if !r.Changed() {
		return append(details, "already clean")
	}
	for _, change := range []struct {
		count int
		name  string
	}{
		{r.Removed(), "removed"},
		{r.Merged, "merged"},
		{r.Edited, "edited"},
	} {
		if change.count > 0 {
			details = append(details, fmt.Sprintf("%d %s", change.count, change.name))
		}
	}
	return details
}

// findings tells what was removed from cues.
func findings(r cleaner.Report) []string {
	var details []string
	for _, finding := range []struct {
		count int
		name  string
	}{
		{r.Descriptions, "sound description"},
		{r.Speakers, "speaker name"},
		{r.Lyrics, "lyric"},
		{r.Tags, "formatting tag"},
	} {
		if finding.count > 0 {
			details = append(details, ui.Count(finding.count, finding.name))
		}
	}
	return details
}

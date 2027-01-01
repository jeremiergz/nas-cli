package clean

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/file/clean/internal/cleaner"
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
	cleanDesc       = "Clean tracks using MKVPropEdit tool"
	delete          bool
	dryRun          bool
	languageRegions []string
	maxParallel     int
	videoExtensions []string
	yes             bool

	shouldOverrideLanguageRegions bool

	langRegionRegexp = regexp.MustCompile(`^[a-z]{3}=[a-z]{2}-[a-z]{2}$`)
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "clean [directory]",
		Aliases: []string{"cln"},
		Short:   cleanDesc,
		Long: cleanDesc + `.

Names of the tracks, tags and attachments are removed, and the languages and forced flags are set consistently.
Image subtitles (PGS) are also removed, and are listed before asking for a confirmation.
MKV files are changed in place, without a backup. Other formats are first converted to MKV, keeping the original as
_<name>.bak unless --delete is set. Nothing is encoded again, so the quality does not change.`,
		Example: `  nas file clean ~/Downloads
  nas file clean --dry-run
  nas file clean --lang-region fre=fr-ca --delete`,
		Args: cobra.MaximumNArgs(1),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			for _, command := range []string{cmdutil.CommandMKVMerge, cmdutil.CommandMKVPropEdit} {
				if _, err := exec.LookPath(command); err != nil {
					return fmt.Errorf("command not found: %s", command)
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

			if len(languageRegions) > 0 {
				shouldOverrideLanguageRegions = true
				flag := cmd.Flag("lang-region")
				for _, region := range languageRegions {
					isValid := langRegionRegexp.MatchString(region)
					if !isValid {
						flagNames := []string{}
						if flag.Shorthand != "" {
							flagNames = append(flagNames, fmt.Sprintf("-%s", flag.Shorthand))
						}
						flagNames = append(flagNames, fmt.Sprintf("--%s", flag.Name))
						flagStr := strings.Join(flagNames, ", ")
						return fmt.Errorf(`invalid argument %q for %q flag: expected format is "lang=region"`, region, flagStr)
					}
					parts := strings.Split(region, "=")
					lang := parts[0]
					region := parts[1]
					util.SetDefaultLanguageRegion(lang, region)
				}
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			files, err := media.Files(config.WD, videoExtensions, false)
			if err != nil {
				return err
			}

			if len(files) == 0 {
				ui.PrintSuccess("No video to clean")
				return nil
			}

			subtitles, err := listPGSSubtitles(cmd.Context(), files)
			if err != nil {
				return err
			}
			printFiles(out, files, subtitles)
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

			question := "Clean " + ui.Count(len(files), "video")
			if count := len(lo.Flatten(subtitles)); count > 0 {
				question += " and remove " + ui.Count(count, "PGS subtitle")
			}
			shouldProcess, err := p.Confirm(question+"?", true)
			if err != nil {
				return err
			}
			if !shouldProcess {
				return nil
			}

			fmt.Fprintln(out)

			err = process(cmd.Context(), out, files)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVarP(&delete, "delete", "d", false, "delete original converted files")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.Flags().StringArrayVar(&languageRegions, "lang-region", nil, "override default language regions")
	cmd.Flags().IntVarP(&maxParallel, "max-parallel", "p", runtime.NumCPU(), "maximum number of parallel processes. 0 means --max-concurrent-threads")
	cmd.Flags().StringArrayVarP(&videoExtensions, "video-ext", "e", util.AcceptedVideoExtensions, "filter video files by extension")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")

	return cmd
}

// listPGSSubtitles returns the subtitles that will be removed from each video.
func listPGSSubtitles(ctx context.Context, files []*media.File) ([][]cleaner.PGSSubtitle, error) {
	spinner, err := cmdutil.StartSpinner("Reading videos...")
	if err != nil {
		return nil, fmt.Errorf("could not start spinner: %w", err)
	}
	defer func() { _ = spinner.Stop() }()

	subtitles := make([][]cleaner.PGSSubtitle, len(files))
	eg := cmdutil.NewGroup(runtime.NumCPU())
	for i, file := range files {
		eg.Go(func() error {
			// A video that cannot be read fails on its own when cleaning it.
			subtitles[i], _ = cleaner.PGSSubtitles(ctx, file.FilePath())
			return ctx.Err()
		})
	}
	return subtitles, eg.Wait()
}

// Prints given videos and the subtitles to remove as a tree.
func printFiles(out io.Writer, files []*media.File, subtitles [][]cleaner.PGSSubtitle) {
	lw := ui.NewTree()
	lw.AppendItem(ui.IconFolder.Title(config.WD, ui.Count(len(files), "video")))

	lw.Indent()
	for i, file := range files {
		lw.AppendItem(ui.File(file.Basename()))
		lw.Indent()
		for _, subtitle := range subtitles[i] {
			lw.AppendItem(ui.IconWarning.Label(ui.Flag(subtitle.Language) + " " + pterm.Yellow("PGS subtitle to remove") +
				"  " + ui.Details(subtitle.Title)))
		}
		lw.UnIndent()
	}
	fmt.Fprintln(out, lw.Render())
}

// Merges show language tracks into one video file.
func process(ctx context.Context, w io.Writer, files []*media.File) error {
	padder := str.NewPadder(lo.Map(files, func(file *media.File, _ int) string { return file.Basename() }))

	return cmdutil.RunWithProgress(w, len(files), maxParallel, func(eg *cmdutil.Group, pw progress.Writer) {
		for _, file := range files {
			eg.Go(func() error {
				paddingLength := padder.PaddingLength(file.Basename(), 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", file.Basename(), paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				c := cleaner.
					New(file, !delete, shouldOverrideLanguageRegions).
					SetOutput(w).
					SetTracker(tracker)
				return c.Run(ctx)
			})
		}
	})
}

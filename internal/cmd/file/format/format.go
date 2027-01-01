package format

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	formatDesc = "Batch media formatting depending on their type"
	dryRun     bool
	extensions []string
	yes        bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "format",
		Aliases: []string{"fmt"},
		Short:   formatDesc,
		Long: formatDesc + `.

Files are renamed the way Plex and the other commands expect. Nothing is renamed if a file would be overwritten.`,
		Example: `  nas file format movies ~/Downloads
  nas file format shows --dry-run`,
		Args: cobra.MaximumNArgs(1),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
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

			selectedOption, err := prompt.SelectMediaType("movies", "shows")
			if err != nil {
				return err
			}

			var subCmd *cobra.Command
			switch selectedOption {
			case "movies":
				subCmd = newMovieCmd()

			case "shows":
				subCmd = newShowCmd()
			default:
				return fmt.Errorf("unknown media type %q", selectedOption)
			}

			fmt.Fprintln(out)

			err = subCmd.RunE(cmd, args)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.PersistentFlags().BoolVar(&dryRun, "dry-run", false, "print result without processing it")
	cmd.PersistentFlags().StringArrayVarP(&extensions, "ext", "e", util.AcceptedVideoExtensions, "filter files by extension")
	cmd.PersistentFlags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")
	cmd.AddCommand(newMovieCmd())
	cmd.AddCommand(newShowCmd())

	return cmd
}

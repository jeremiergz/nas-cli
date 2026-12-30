package format

import (
	"fmt"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	formatDesc = "Batch media formatting depending on their type"
	dryRun     bool
	extensions []string
	yes        bool
)

func New() *cobra.Command {
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:     "format",
		Aliases: []string{"fmt"},
		Short:   formatDesc,
		Long:    formatDesc + ".",
		Args:    cobra.MaximumNArgs(1),
		PersistentPreRunE: func(calledCmd *cobra.Command, args []string) error {
			if cmdutil.DebugMode {
				fmt.Fprintf(calledCmd.OutOrStdout(), "%s PersistentPreRunE\n", calledCmd.CommandPath())
			}

			err := cmdutil.CallParentPersistentPreRunE(cmd, args)
			if err != nil {
				return err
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

			options := []string{
				"movies",
				"shows",
			}

			selectedOption, selectErr := pterm.DefaultInteractiveSelect.
				WithDefaultText("Select media type").
				WithOptions(options).
				Show()
			if selectErr != nil {
				return fmt.Errorf("failed to select media type: %w", selectErr)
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

			err := subCmd.RunE(cmd, args)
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

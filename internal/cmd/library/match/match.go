package match

import (
	"fmt"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"

	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	matchDesc = "Create Plex matching files to facilitate future scans"
)

func New() *cobra.Command {
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:     "match",
		Aliases: []string{"mt"},
		Short:   matchDesc,
		Long:    matchDesc + ".",
		Args:    cobra.MaximumNArgs(1),
		PersistentPreRunE: func(calledCmd *cobra.Command, args []string) error {
			if cmdutil.DebugMode {
				fmt.Fprintf(calledCmd.OutOrStdout(), "%s PersistentPreRunE\n", calledCmd.CommandPath())
			}

			err := cmdutil.CallParentPersistentPreRunE(cmd, args)
			if err != nil {
				return err
			}

			err = svc.SFTP.Connect()
			if err != nil {
				return fmt.Errorf("failed to connect to SFTP server: %w", err)
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			options := []string{
				"movies",
				"tvshows",
				"animes",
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

			case "tvshows":
				subCmd = newTVShowCmd()

			case "animes":
				subCmd = newAnimeCmd()
			default:
				return fmt.Errorf("unknown media type %q", selectedOption)
			}

			fmt.Fprintln(out)

			if err := subCmd.RunE(cmd, args); err != nil {
				return err
			}

			return nil
		},
	}

	cmd.AddCommand(newAnimeCmd())
	cmd.AddCommand(newMovieCmd())
	cmd.AddCommand(newTVShowCmd())

	return cmd
}

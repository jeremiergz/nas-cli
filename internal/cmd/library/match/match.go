package match

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/prompt"
	svc "github.com/jeremiergz/nas-cli/internal/service"
)

var (
	matchDesc = "Create Plex matching files to facilitate future scans"
	yes       bool
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "match",
		Aliases: []string{"mt"},
		Short:   matchDesc,
		Long: matchDesc + `.

The IDs that Plex found for a show are saved in a .plexmatch file of its folder, so that it is never matched with another
one. Shows whose file is already right are left out, and those without usable IDs are skipped with a warning.`,
		Example: `  nas library match tvshows
  nas library match animes --yes`,
		Args: cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			err := svc.SFTP.Connect()
			if err != nil {
				return fmt.Errorf("failed to connect to SFTP server: %w", err)
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			selectedOption, err := prompt.SelectMediaType("tvshows", "animes")
			if err != nil {
				return err
			}

			var subCmd *cobra.Command
			switch selectedOption {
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

	cmd.PersistentFlags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")
	cmd.AddCommand(newAnimeCmd())
	cmd.AddCommand(newTVShowCmd())

	return cmd
}

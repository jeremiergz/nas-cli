package format

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/ui"
)

var (
	showDesc  = "Batch format shows"
	showNames []string
)

func newShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "shows [directory]",
		Aliases: []string{"show", "s"},
		Short:   showDesc,
		Long: showDesc + `.

Episodes are renamed to "<name> - S<season>E<episode>.<extension>". The name is guessed, then asked for each show
unless --yes is set.`,
		Example: `  nas file format shows ~/Downloads
  nas file format shows --yes --name "The Office"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shows, err := media.ParseShows(config.WD, extensions, false)
			if err != nil {
				return err
			}

			if len(showNames) > 0 {
				if len(showNames) != len(shows) {
					return fmt.Errorf("names must be provided for all shows")
				}
				for index, showName := range showNames {
					shows[index].SetName(showName)
				}
			}

			if len(shows) == 0 {
				ui.PrintSuccess("No show to format")
				return nil
			}

			media.PrintShows(cmd.OutOrStdout(), config.WD, shows)

			if dryRun {
				return checkRenamings(config.WD, showRenamings(shows))
			}

			if yes {
				fmt.Fprintln(cmd.OutOrStdout())
				return rename(config.WD, showRenamings(shows), config.UID, config.GID)
			}

			return processShows(cmd.Context(), cmd.OutOrStdout(), config.WD, shows, config.UID, config.GID, prompt.NewInteractive())
		},
	}

	cmd.Flags().StringArrayVarP(&showNames, "name", "n", nil, "override show name")

	return cmd
}

// Asks for the name of each show using the given prompter, then renames all of their episodes.
func processShows(_ context.Context, w io.Writer, wd string, shows []*media.Show, owner, group int, p prompt.Prompter) error {
	for _, show := range shows {
		fmt.Fprintln(w)

		showName, err := p.Input(ui.IconShow.Title("Name"), show.Name())
		if err != nil {
			return err
		}
		show.SetName(showName)
	}

	fmt.Fprintln(w)

	return rename(wd, showRenamings(shows), owner, group)
}

func showRenamings(shows []*media.Show) []renaming {
	var renamings []renaming
	for _, show := range shows {
		for _, season := range show.Seasons() {
			for _, episode := range season.Episodes() {
				renamings = append(renamings, renaming{from: episode.Basename(), to: episode.FullName()})
			}
		}
	}
	return renamings
}

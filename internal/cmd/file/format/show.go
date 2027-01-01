package format

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	showDesc  = "Batch format shows"
	showNames []string
)

func newShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "shows <directory>",
		Aliases: []string{"show", "s"},
		Short:   showDesc,
		Long:    showDesc + ".",
		Args:    cobra.MaximumNArgs(1),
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

			if !dryRun {
				var p prompt.Prompter
				if yes {
					p = prompt.NewAuto()
				} else {
					p = prompt.NewInteractive()
				}
				return processShows(cmd.Context(), cmd.OutOrStdout(), config.WD, shows, config.UID, config.GID, p)
			}

			return nil
		},
	}

	cmd.Flags().StringArrayVarP(&showNames, "name", "n", nil, "override show name")

	return cmd
}

// Processes listed shows using the given prompter for user interaction.
func processShows(_ context.Context, w io.Writer, wd string, shows []*media.Show, owner, group int, p prompt.Prompter) error {
	for _, show := range shows {
		fmt.Fprintln(w)

		showName, err := p.Input(ui.IconShow.Title("Name"), show.Name())
		if err != nil {
			return err
		}
		show.SetName(showName)

		for _, season := range show.Seasons() {
			for _, episode := range season.Episodes() {
				currentPath := filepath.Join(wd, episode.Basename())
				newPath := filepath.Join(wd, episode.FullName())

				if err := os.Rename(currentPath, newPath); err != nil {
					return fmt.Errorf("could not rename %s to %s: %w", currentPath, newPath, err)
				}

				if err := fsutil.SetOwnerAndMode(newPath, owner, group, config.FileMode); err != nil {
					return err
				}

				ui.PrintSuccess("%s", episode.FullName())
			}
		}
	}

	return nil
}

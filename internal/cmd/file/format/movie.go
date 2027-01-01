package format

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	movieDesc = "Batch format movies"
)

func newMovieCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "movies <directory>",
		Aliases: []string{"movie", "m"},
		Short:   movieDesc,
		Long:    movieDesc + ".",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			movies, err := media.ParseMovies(config.WD, extensions, false)
			if err != nil {
				return err
			}

			if len(movies) == 0 {
				ui.PrintSuccess("No movie to format")
				return nil
			}

			media.PrintMovies(cmd.OutOrStdout(), config.WD, movies)

			if !dryRun {
				var p prompt.Prompter
				if yes {
					p = prompt.NewAuto()
				} else {
					p = prompt.NewInteractive()
				}
				return processMovies(cmd.Context(), cmd.OutOrStdout(), config.WD, movies, config.UID, config.GID, p)
			}

			return nil
		},
	}

	return cmd
}

// Processes listed movies using the given prompter for user interaction.
func processMovies(_ context.Context, w io.Writer, wd string, movies []*media.Movie, owner, group int, p prompt.Prompter) error {
	for _, m := range movies {
		fmt.Fprintln(w)

		titleInput, err := p.Input(ui.IconMovie.Title("Name"), m.Name())
		if err != nil {
			return err
		}

		yearInput, err := p.Input(ui.IconCalendar.Title("Year"), strconv.Itoa(m.Year()))
		if err != nil {
			return err
		}
		yearInt, err := strconv.Atoi(yearInput)
		if err != nil {
			continue
		}
		m.SetName(titleInput)
		m.SetYear(yearInt)

		currentPath := filepath.Join(wd, m.Basename())
		newPath := filepath.Join(wd, m.FullName())

		if err := os.Rename(currentPath, newPath); err != nil {
			return fmt.Errorf("could not rename %s to %s: %w", currentPath, newPath, err)
		}

		if err := fsutil.SetOwnerAndMode(newPath, owner, group, config.FileMode); err != nil {
			return err
		}

		ui.PrintSuccess("%s", m.FullName())
	}

	return nil
}

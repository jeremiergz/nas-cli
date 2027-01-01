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
					for _, m := range movies {
						if !isValidYear(m.Year()) {
							return fmt.Errorf("could not find the year of %s, which has to be entered without --yes", m.Basename())
						}
					}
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

		year, err := inputYear(p, m)
		if err != nil {
			return err
		}
		m.SetName(titleInput)
		m.SetYear(year)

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

// inputYear asks for the year of a movie until it is valid.
func inputYear(p prompt.Prompter, m *media.Movie) (int, error) {
	defaultYear := ""
	if isValidYear(m.Year()) {
		defaultYear = strconv.Itoa(m.Year())
	}
	for {
		input, err := p.Input(ui.IconCalendar.Title("Year"), defaultYear)
		if err != nil {
			return 0, err
		}
		if year, err := strconv.Atoi(input); err == nil && isValidYear(year) {
			return year, nil
		}
		ui.PrintWarning("%q is not a year", input)
	}
}

// isValidYear reports whether the other commands can read given year in the name of a movie.
func isValidYear(year int) bool {
	return year >= 1000 && year <= 9999
}

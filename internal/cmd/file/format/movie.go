package format

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/ui"
)

var (
	movieDesc = "Batch format movies"
)

func newMovieCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "movies [directory]",
		Aliases: []string{"movie", "m"},
		Short:   movieDesc,
		Long: movieDesc + `.

Movies are renamed to "<name> (<year>).<extension>". The name and the year are guessed, then asked for each movie
unless --yes is set.`,
		Example: `  nas file format movies ~/Downloads
  nas file format movies --dry-run
  nas file format movies --yes --ext mkv`,
		Args: cobra.MaximumNArgs(1),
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

			if dryRun {
				return checkRenamings(config.WD, movieRenamings(movies))
			}

			if yes {
				for _, m := range movies {
					if !isValidYear(m.Year()) {
						return fmt.Errorf("could not find the year of %s, which has to be entered without --yes", m.Basename())
					}
				}
				fmt.Fprintln(cmd.OutOrStdout())
				return rename(config.WD, movieRenamings(movies), config.UID, config.GID)
			}

			return processMovies(cmd.Context(), cmd.OutOrStdout(), config.WD, movies, config.UID, config.GID, prompt.NewInteractive())
		},
	}

	return cmd
}

// Asks for the name of each movie using the given prompter, then renames them all.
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
	}

	fmt.Fprintln(w)

	return rename(wd, movieRenamings(movies), owner, group)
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

func movieRenamings(movies []*media.Movie) []renaming {
	return lo.Map(movies, func(m *media.Movie, _ int) renaming {
		return renaming{from: m.Basename(), to: m.FullName()}
	})
}

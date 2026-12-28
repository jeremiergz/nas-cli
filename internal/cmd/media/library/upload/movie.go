package upload

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	movieDesc  = "Upload movies"
	flagSortBy SortBy
)

func newMovieCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "movies <assets>",
		Aliases: []string{"movie", "mov", "m"},
		Short:   movieDesc,
		Long:    movieDesc + ".",
		Args:    cobra.MaximumNArgs(0),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if cmdutil.DebugMode {
				fmt.Fprintf(cmd.OutOrStdout(), "%s PreRunE\n", cmd.CommandPath())
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			err := processMovies(cmd.Context(), cmd.OutOrStdout())
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.MarkFlagDirname("assets")
	cmd.MarkFlagFilename("assets")
	// Must be set before VarP, which records the current value as the default.
	flagSortBy = SortByYear
	cmd.Flags().VarP(&flagSortBy, "sort-by", "s", "sort results by: year|name")
	cmd.RegisterFlagCompletionFunc("sort-by", sortByCompletion)

	return cmd
}

// SortBy is the value of the --sort-by flag.
type SortBy string

// Enumeration values for the SortBy type.
const (
	SortByYear SortBy = "year"
	SortByName SortBy = "name"
)

// String implements [pflag.Value].
func (s *SortBy) String() string {
	return string(*s)
}

// Set implements [pflag.Value]. It accepts values and their shorthands, ignoring case.
func (s *SortBy) Set(value string) error {
	switch strings.ToLower(value) {
	case "year", "y":
		*s = SortByYear
	case "name", "n":
		*s = SortByName
	default:
		return fmt.Errorf("must be one of: %s, %s", SortByYear, SortByName)
	}

	return nil
}

// Type implements [pflag.Value]. It is empty so that no type name is shown in the help output.
func (s *SortBy) Type() string {
	return ""
}

func processMovies(ctx context.Context, out io.Writer) error {
	movies, err := media.ListMovies(config.WD, []string{util.ExtensionMKV}, recursive)
	if err != nil {
		return err
	}

	if len(movies) == 0 {
		pterm.Success.Println("Nothing to upload")
		return nil
	}

	switch flagSortBy {
	case SortByYear:
		media.SortMoviesByYear(movies)
	case SortByName:
		media.SortMoviesByName(movies)
	}

	uploads := make([]*upload, len(movies))
	for i, movie := range movies {
		movieDirname := strings.TrimSuffix(movie.FullName(), fmt.Sprintf(".%s", movie.Extension()))
		uploads[i] = &upload{
			File:        movie,
			Destination: filepath.Join(remoteDirWithLowestUsage, movieDirname, movie.Basename()),
			DisplayName: movie.FullName(),
		}
		if len(movie.Images()) > 0 {
			uploads[i].ImageFiles = movie.Images()
		}
	}

	err = process(ctx, out, uploads, media.KindMovie)
	if err != nil {
		return err
	}

	return nil
}

func sortByCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	return []string{
		"year\tsort by year",
		"name\tsort by name",
	}, cobra.ShellCompDirectiveNoFileComp
}

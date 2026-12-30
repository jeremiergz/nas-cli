package media

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pterm/pterm"
	"github.com/samber/lo"

	"github.com/jeremiergz/nas-cli/internal/image"
	"github.com/jeremiergz/nas-cli/internal/media/internal/parser"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	_ MediaFile = (*Movie)(nil)
)

// Holds information about a file parsed as a movie such as its title and year.
type Movie struct {
	*file

	images []*image.Image
	title  string
	year   int
}

// Sorts movies by name in ascending order.
func SortMoviesByName(movies []*Movie) {
	slices.SortFunc(movies, func(a, b *Movie) int {
		return strings.Compare(a.Name(), b.Name())
	})
}

// Sorts movies by year in ascending order.
func SortMoviesByYear(movies []*Movie) {
	slices.SortFunc(movies, func(a, b *Movie) int {
		return a.Year() - b.Year()
	})
}

// Lists movies in given folder. Useful when name is in expected format and can be parsed with a simple regexp.
//
// Result can be filtered by extensions.
func ListMovies(wd string, extensions []string, recursive bool) ([]*Movie, error) {
	return listMoviesWithParser(wd, extensions, recursive, parseMovieWithRegexp)
}

// Parses movies in given folder. Useful when name is not in expected format and requires a more complex parsing logic.
//
// Result can be filtered by extensions.
func ParseMovies(wd string, extensions []string, recursive bool) ([]*Movie, error) {
	return listMoviesWithParser(wd, extensions, recursive, parseMovieWithParser)
}

func (m *Movie) Images() []*image.Image {
	return m.images
}

func (m *Movie) Name() string {
	return m.title
}

func (m *Movie) SetName(name string) {
	m.title = name
}

func (m *Movie) FullName() string {
	return fmt.Sprintf(
		"%s (%d).%s",
		m.Name(),
		m.Year(),
		m.Extension(),
	)
}

func (m *Movie) Year() int {
	return m.year
}

func (m *Movie) SetYear(year int) {
	m.year = year
}

// Prints given movies array as a tree.
func PrintMovies(out io.Writer, wd string, movies []*Movie) {
	lw := cmdutil.NewListWriter()
	moviesCount := len(movies)

	lw.AppendItem(
		fmt.Sprintf(
			"%s (%d %s)",
			wd,
			moviesCount,
			lo.Ternary(moviesCount <= 1, "movie", "movies"),
		),
	)

	lw.Indent()
	for _, m := range movies {
		lw.AppendItem(
			fmt.Sprintf(
				"%s  <-  %s",
				filepath.Join(fmt.Sprintf("%s (%d)", m.Name(), m.Year()), m.FullName()),
				pterm.Gray(m.Basename()),
			),
		)
	}

	fmt.Fprintln(out, lw.Render())
}

var movieParsingRegexp = regexp.MustCompile(`^(?<name>.+)\s\((?<year>\d{4})\)\.(?<extension>.{3})$`)

func parseMovieWithRegexp(basename string) (name string, year int, extension string, err error) {
	matches := movieParsingRegexp.FindStringSubmatch(basename)
	if len(matches) != 4 {
		return "", 0, "", errors.New("filename does not match expected format")
	}

	name = matches[1]
	year, _ = strconv.Atoi(matches[2])
	extension = matches[3]

	return name, year, extension, nil
}

func parseMovieWithParser(basename string) (name string, year int, extension string, err error) {
	movie, err := parser.Parse(basename)
	if err != nil {
		return "", 0, "", fmt.Errorf("failed to parse movie %s: %w", basename, err)
	}

	movie.Title = util.ToTitleCase(movie.Title)

	return movie.Title, movie.Year, movie.Container, nil
}

func listMoviesWithParser(
	wd string,
	extensions []string,
	recursive bool,
	parser func(basename string) (name string, year int, extension string, err error),
) ([]*Movie, error) {
	toProcess, err := fsutil.List(wd, extensions, nil, recursive)
	if err != nil {
		return nil, err
	}
	images := imageLister{}
	movies := []*Movie{}
	for _, path := range toProcess {
		basename := filepath.Base(path)

		name, year, extension, err := parser(basename)
		if err != nil {
			return nil, fmt.Errorf("failed to parse movie %s: %w", basename, err)
		}

		filePath := filepath.Join(wd, path)
		f, err := newFile(basename, extension, filePath)
		if err != nil {
			return nil, err
		}

		referenceName := strings.TrimSuffix(basename, filepath.Ext(basename))
		baseImages, err := images.baseImages(filepath.Dir(filePath), referenceName)
		if err != nil {
			return nil, fmt.Errorf("failed to list movie images for %s: %w", referenceName, err)
		}

		movies = append(movies, &Movie{
			file:   f,
			images: baseImages,
			title:  name,
			year:   year,
		})
	}
	return movies, nil
}

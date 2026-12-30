package media

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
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
	_ MediaFile = (*Episode)(nil)
)

// Holds information about a show such as its name and seasons.
type Show struct {
	images        []*image.Image
	name          string
	seasons       []*Season
	seasonsCount  int
	episodesCount int
}

// Lists shows in given folder. Useful when name is in expected format and can be parsed with a simple regexp.
//
// Result can be filtered by extensions.
func ListShows(wd string, extensions []string, recursive bool) ([]*Show, error) {
	return listShowsWithParser(wd, extensions, recursive, parseShowWithRegexp)
}

// Parses shows in given folder. Useful when name is not in expected format and requires a more complex parsing logic.
//
// Result can be filtered by extensions.
func ParseShows(wd string, extensions []string, recursive bool) ([]*Show, error) {
	return listShowsWithParser(wd, extensions, recursive, parseShowWithParser)
}

func (s *Show) Images() []*image.Image {
	return s.images
}

func (s *Show) Name() string {
	return s.name
}

func (s *Show) SetName(name string) {
	s.name = name
}

func (s *Show) Seasons() []*Season {
	return s.seasons
}

func (s *Show) SeasonsCount() int {
	return s.seasonsCount
}

func (s *Show) EpisodesCount() int {
	return s.episodesCount
}

// Holds information about a season such as its index and episodes.
type Season struct {
	name     string
	index    int
	show     *Show
	episodes []*Episode
}

func (s *Season) Name() string {
	return s.name
}

func (s *Season) Index() int {
	return s.index
}

func (s *Season) Show() *Show {
	return s.show
}

func (s *Season) Episodes() []*Episode {
	return s.episodes
}

// Holds information about an episode such as its index and subtitles.
type Episode struct {
	*file

	index    int
	rangeEnd int
	season   *Season
}

func (e *Episode) Index() int {
	return e.index
}

func (e *Episode) Name() string {
	width := max(numberOfDigits(e.Index()), 2)
	if e.rangeEnd > 0 {
		endWidth := max(numberOfDigits(e.rangeEnd), 2)
		return fmt.Sprintf("%s - S%02dE%0*d-E%0*d",
			e.Season().Show().Name(),
			e.Season().Index(),
			width,
			e.Index(),
			endWidth,
			e.rangeEnd,
		)
	}

	return fmt.Sprintf("%s - S%02dE%0*d",
		e.Season().Show().Name(),
		e.Season().Index(),
		width,
		e.Index(),
	)
}

func (e *Episode) FullName() string {
	return fmt.Sprintf("%s.%s",
		e.Name(),
		e.Extension(),
	)
}

func (e *Episode) Season() *Season {
	return e.season
}

// seasonImages lists the season posters named "<referenceName>.S<number>" in dir.
func (l imageLister) seasonImages(dir, referenceName string) (imageFiles []*image.Image, err error) {
	names, err := l.fileNames(dir)
	if err != nil {
		return nil, err
	}

	seasonImageRegexp := regexp.MustCompile(`^` + regexp.QuoteMeta(referenceName) + `\.[sS](\d{2,})$`)

	for _, name := range names {
		fileName := strings.TrimSuffix(name, filepath.Ext(name))
		matches := seasonImageRegexp.FindStringSubmatch(fileName)
		if matches == nil {
			continue
		}

		seasonNumber, err := strconv.Atoi(matches[1])
		if err != nil {
			return nil, fmt.Errorf("failed to parse season number for %s: %w", fileName, err)
		}

		imageFileNamePrefix := lo.Ternary(
			seasonNumber == 0,
			"season-specials-poster",
			fmt.Sprintf("Season%02d", seasonNumber),
		)
		imageFileName := fmt.Sprintf("Season %d/%s", seasonNumber, imageFileNamePrefix)
		imageFiles = append(imageFiles, image.New(imageFileName, filepath.Join(dir, name), image.KindPoster))
	}

	return imageFiles, nil
}

// Prints given shows as a tree.
func PrintShows(out io.Writer, wd string, shows []*Show) {
	lw := cmdutil.NewListWriter()
	showsCount := len(shows)

	lw.AppendItem(
		fmt.Sprintf(
			"%s (%d %s)",
			wd,
			showsCount,
			lo.Ternary(showsCount <= 1, "show", "shows"),
		),
	)

	lw.Indent()
	for _, show := range shows {
		lw.AppendItem(
			fmt.Sprintf(
				"%s (%d %s / %d %s)",
				show.Name(),
				show.SeasonsCount(),
				lo.Ternary(show.SeasonsCount() <= 1, "season", "seasons"),
				show.EpisodesCount(),
				lo.Ternary(show.EpisodesCount() <= 1, "episode", "episodes"),
			),
		)

		lw.Indent()
		for _, season := range show.Seasons() {
			episodesCount := len(season.Episodes())
			episodeStr := "episodes"
			if episodesCount == 1 {
				episodeStr = "episode"
			}
			lw.AppendItem(
				fmt.Sprintf(
					"%s (%d %s)",
					season.Name(),
					episodesCount,
					episodeStr,
				),
			)
			lw.Indent()
			for _, episode := range season.Episodes() {
				lw.AppendItem(fmt.Sprintf(
					"%s  <-  %s",
					episode.FullName(),
					pterm.Gray(episode.Basename()),
				),
				)
			}
			lw.UnIndent()
		}
		lw.UnIndent()
	}

	fmt.Fprintln(out, lw.Render())
}

var showParsingRegexp = regexp.MustCompile(`^(?<name>.+)\s-\sS(?<season>\d{2})E(?<episode>\d{2,4})(?:-E?\d{2,4})?\.(?<extension>.{3})$`)
var showEpisodeRangeRegexp = regexp.MustCompile(`(?i)S\d{1,2}E\d{2,4}-E?(\d{2,4})(?:[^0-9]|$)`)

func parseShowWithRegexp(basename string) (name string, seasonNumber, episodeNumber int, extension string, err error) {
	matches := showParsingRegexp.FindStringSubmatch(basename)
	if len(matches) != 5 {
		return "", 0, 0, "", errors.New("filename does not match expected format")
	}

	name = matches[1]
	seasonNumber, _ = strconv.Atoi(matches[2])
	episodeNumber, _ = strconv.Atoi(matches[3])
	extension = matches[4]

	return name, seasonNumber, episodeNumber, extension, nil
}

func parseShowWithParser(basename string) (name string, seasonNumber, episodeNumber int, extension string, err error) {
	show, err := parser.Parse(basename)
	if err != nil {
		return "", 0, 0, "", fmt.Errorf("failed to parse show %s: %w", basename, err)
	}

	show.Title = util.ToTitleCase(show.Title)

	return show.Title, show.Season, show.Episode, show.Container, nil
}

func listShowsWithParser(
	wd string,
	extensions []string,
	recursive bool,
	parser func(basename string) (name string, seasonNumber, episodeNumber int, extension string, err error),
) ([]*Show, error) {
	toProcess, err := fsutil.List(wd, extensions, nil, recursive)
	if err != nil {
		return nil, err
	}
	images := imageLister{}
	shows := []*Show{}
	showsByName := map[string]*Show{}
	for _, path := range toProcess {
		basename := filepath.Base(path)

		name, seasonNumber, episodeNumber, extension, err := parser(basename)
		if err != nil {
			return nil, fmt.Errorf("failed to parse show %s: %w", basename, err)
		}

		show, ok := showsByName[name]
		if !ok {
			baseImages, err := images.baseImages(wd, name)
			if err != nil {
				return nil, fmt.Errorf("failed to list show images for %s: %w", name, err)
			}

			seasonImages, err := images.seasonImages(wd, name)
			if err != nil {
				return nil, fmt.Errorf("failed to list show season images for %s: %w", name, err)
			}

			show = &Show{
				images:  slices.Concat(baseImages, seasonImages),
				name:    name,
				seasons: []*Season{},
			}
			showsByName[name] = show
			shows = append(shows, show)
		}

		f, err := newFile(basename, extension, filepath.Join(wd, path))
		if err != nil {
			return nil, err
		}

		season := show.season(seasonNumber)
		season.episodes = append(season.episodes, &Episode{
			file:     f,
			index:    episodeNumber,
			rangeEnd: showEpisodeRangeEnd(basename),
			season:   season,
		})
	}

	for _, show := range shows {
		slices.SortFunc(show.seasons, func(i, j *Season) int {
			return cmp.Compare(i.index, j.index)
		})
		show.seasonsCount = len(show.seasons)
		for _, season := range show.seasons {
			slices.SortStableFunc(season.episodes, func(i, j *Episode) int {
				return cmp.Compare(i.index, j.index)
			})
			show.episodesCount += len(season.episodes)
		}
	}

	return shows, nil
}

// season returns the season with given number, adding it to the show if needed.
func (s *Show) season(number int) *Season {
	for _, season := range s.seasons {
		if season.index == number {
			return season
		}
	}

	season := &Season{
		episodes: []*Episode{},
		index:    number,
		name:     fmt.Sprintf("Season %d", number),
		show:     s,
	}
	s.seasons = append(s.seasons, season)

	return season
}

func numberOfDigits(n int) int {
	return len(strconv.Itoa(int(math.Abs(float64(n)))))
}

func showEpisodeRangeEnd(basename string) int {
	matches := showEpisodeRangeRegexp.FindStringSubmatch(basename)
	if len(matches) != 2 {
		return 0
	}

	rangeEnd, _ := strconv.Atoi(matches[1])
	return rangeEnd
}

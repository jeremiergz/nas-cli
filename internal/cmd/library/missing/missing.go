package missing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/plex"
	"github.com/jeremiergz/nas-cli/internal/service/tmdb"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	missingDesc = "List aired episodes missing from anime and TV show libraries"
)

type show struct {
	name     string
	kind     string
	tmdbID   string
	episodes map[int]map[int]struct{}
	// Why the show cannot be checked, which must not prevent from checking the others.
	skipped error
}

type plexGUID struct {
	ID string `json:"id"`
}

type plexGUIDList []plexGUID

func (guids *plexGUIDList) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*guids = plexGUIDList{{ID: single}}
		return nil
	}

	var object plexGUID
	if err := json.Unmarshal(data, &object); err == nil && object.ID != "" {
		*guids = plexGUIDList{object}
		return nil
	}

	var list []plexGUID
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("unsupported Plex GUID format: %s: %w", data, err)
	}
	*guids = list
	return nil
}

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "missing",
		Short: missingDesc,
		Long: missingDesc + `.

Episodes in Plex are compared with those on TMDB, which requires the tmdb.api.key configuration entry. Specials are
ignored, and shows that TMDB does not know are skipped with a warning.`,
		Example: `  nas library missing tvshows
  nas library missing animes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := selectLibraryKind(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			return processMissing(cmd, kind)
		},
	}
	cmd.AddCommand(newTVShowCmd())
	cmd.AddCommand(newAnimeCmd())
	return cmd
}

func processMissing(cmd *cobra.Command, kind string) error {
	apiKey := viper.GetString(config.KeyTMDBAPIKey)
	if apiKey == "" {
		return fmt.Errorf("%s configuration entry is missing; set it with `%s config set %s <api-key>`",
			config.KeyTMDBAPIKey, config.AppName, config.KeyTMDBAPIKey)
	}

	spinner, err := cmdutil.StartSpinner("Loading shows and comparing episodes...")
	if err != nil {
		return fmt.Errorf("could not start spinner: %w", err)
	}
	defer func() { _ = spinner.Stop() }()

	var spinnerUpdateMu sync.Mutex
	var loadedSeries atomic.Int32
	updateLoaded := func(total int) {
		spinnerUpdateMu.Lock()
		defer spinnerUpdateMu.Unlock()
		loaded := loadedSeries.Load()
		spinner.UpdateText(fmt.Sprintf("Loaded %d/%d series...", loaded, total))
	}
	shows, err := listShows(cmd.Context(), kind, func(total int) {
		updateLoaded(total)
	}, func(total int) {
		loadedSeries.Add(1)
		updateLoaded(total)
	})
	if err != nil {
		return err
	}

	spinnerUpdateMu.Lock()
	spinner.UpdateText(comparisonProgress(0, len(shows), 0))
	spinnerUpdateMu.Unlock()
	service := tmdb.NewService(apiKey)
	var comparedShows atomic.Int32
	service.SetRateLimitHandler(func(delay time.Duration) {
		spinnerUpdateMu.Lock()
		defer spinnerUpdateMu.Unlock()
		spinner.UpdateText(comparisonProgress(int(comparedShows.Load()), len(shows), delay))
	})
	results := make([]showMissing, len(shows))
	hasMissing := make([]bool, len(shows))
	checkedAt := time.Now()
	group, ctx := cmdutil.NewGroupWithContext(cmd.Context(), 0)
	for index, item := range shows {
		group.Go(func() error {
			if item.skipped == nil {
				notStored, err := item.findMissing(ctx, service, checkedAt)
				if err != nil {
					return fmt.Errorf("could not check %s %q: %w", item.kind, item.name, err)
				}
				if len(notStored) > 0 {
					results[index] = showMissing{show: item, episodes: notStored}
					hasMissing[index] = true
				}
			}
			completed := int(comparedShows.Add(1))
			spinnerUpdateMu.Lock()
			spinner.UpdateText(comparisonProgress(completed, len(shows), 0))
			spinnerUpdateMu.Unlock()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	missingShows, missingCount := collectMissing(results, hasMissing)

	if err := spinner.Stop(); err != nil {
		return fmt.Errorf("could not stop spinner: %w", err)
	}
	if missingCount == 0 {
		ui.PrintSuccess("No missing episode")
	} else if err := renderMissing(cmd.OutOrStdout(), kind, missingShows, missingCount); err != nil {
		return err
	}
	for _, item := range shows {
		if item.skipped != nil {
			ui.PrintWarning("%s skipped: %v", item.name, item.skipped)
		}
	}
	return nil
}

// findMissing returns the aired episodes that are not stored. If the data of TMDB cannot be used, the show is marked
// as skipped.
func (s *show) findMissing(ctx context.Context, service *tmdb.Service, now time.Time) ([]tmdb.Episode, error) {
	catalog, err := service.Episodes(ctx, s.tmdbID, s.episodes)
	if errors.Is(err, tmdb.ErrNotFound) {
		s.skipped = err
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	missing, err := missingEpisodes(s.episodes, catalog, now)
	s.skipped = err
	return missing, nil
}

type showMissing struct {
	show     *show
	episodes []tmdb.Episode
}

func comparisonProgress(completed, total int, rateLimitDelay time.Duration) string {
	progress := fmt.Sprintf("Compared %d/%d shows...", completed, total)
	if rateLimitDelay > 0 {
		progress = fmt.Sprintf("Compared %d/%d shows; TMDB rate limited, retrying in %s...",
			completed, total, rateLimitDelay.Round(time.Second))
	}
	return progress
}

func collectMissing(results []showMissing, hasMissing []bool) ([]showMissing, int) {
	missingShows := make([]showMissing, 0, len(results))
	missingCount := 0
	for index, result := range results {
		if index >= len(hasMissing) || !hasMissing[index] {
			continue
		}
		missingCount += len(result.episodes)
		missingShows = append(missingShows, result)
	}
	return missingShows, missingCount
}

func selectLibraryKind(out io.Writer) (string, error) {
	selectedKind, err := prompt.SelectMediaType("tvshows", "animes")
	if err != nil {
		return "", err
	}
	fmt.Fprintln(out)
	return selectedKind, nil
}

func renderMissing(out io.Writer, kind string, results []showMissing, count int) error {
	tree := ui.NewTree()
	_, kindName := ui.MediaType(kind)
	tree.AppendItem(ui.IconLibrary.Title(kindName, ui.Count(count, "missing episode")))

	for _, result := range results {
		tree.Indent()
		tree.AppendItem(ui.IconShow.Title(result.show.name, ui.Count(len(result.episodes), "episode")))

		seasonNumbers := make([]int, 0)
		episodesBySeason := make(map[int][]tmdb.Episode)
		for _, episode := range result.episodes {
			if _, exists := episodesBySeason[episode.SeasonNumber]; !exists {
				seasonNumbers = append(seasonNumbers, episode.SeasonNumber)
			}
			episodesBySeason[episode.SeasonNumber] = append(episodesBySeason[episode.SeasonNumber], episode)
		}
		slices.Sort(seasonNumbers)
		for _, seasonNumber := range seasonNumbers {
			tree.Indent()
			tree.AppendItem(fmt.Sprintf("Season %d", seasonNumber))
			for _, episode := range episodesBySeason[seasonNumber] {
				tree.Indent()
				tree.AppendItem(pterm.Red(fmt.Sprintf("S%02dE%02d", episode.SeasonNumber, episode.EpisodeNumber)) + "  " + episode.Name)
				tree.UnIndent()
			}
			tree.UnIndent()
		}
		tree.UnIndent()
	}
	_, err := fmt.Fprintln(out, tree.Render())
	if err != nil {
		return fmt.Errorf("failed to write missing episode tree: %w", err)
	}
	return nil
}

func missingEpisodes(stored map[int]map[int]struct{}, catalog []tmdb.Episode, now time.Time) ([]tmdb.Episode, error) {
	today, err := time.Parse(time.DateOnly, now.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("invalid current date: %w", err)
	}
	var missing []tmdb.Episode
	for _, episode := range catalog {
		if episode.SeasonNumber <= 0 || episode.EpisodeNumber < 1 || episode.AirDate == "" {
			continue
		}
		airDate, err := time.Parse(time.DateOnly, episode.AirDate)
		if err != nil {
			return nil, fmt.Errorf("invalid air date %q for S%02dE%02d: %w",
				episode.AirDate, episode.SeasonNumber, episode.EpisodeNumber, err)
		}
		if airDate.After(today) {
			continue
		}
		if _, exists := stored[episode.SeasonNumber][episode.EpisodeNumber]; !exists {
			missing = append(missing, episode)
		}
	}
	return missing, nil
}

func listShows(ctx context.Context, kind string, onTotal func(int), onLoaded func(int)) ([]*show, error) {
	libraryKinds := map[string]string{
		"animes":  "anime",
		"tvshows": "TV show",
	}
	displayKind, ok := libraryKinds[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported media type %q; expected tvshows or animes", kind)
	}

	client := plex.NewService(
		viper.GetString(config.KeyPlexAPIURL),
		viper.GetString(config.KeyPlexAPIToken),
	)

	sectionID, err := client.LibraryID(ctx, plex.LibraryKind(kind))
	if err != nil {
		return nil, err
	}
	var listing struct {
		MediaContainer struct {
			Metadata []struct {
				RatingKey string `json:"ratingKey"`
				Title     string `json:"title"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := client.Get(ctx, fmt.Sprintf("/library/sections/%d/all", sectionID), &listing); err != nil {
		return nil, fmt.Errorf("failed to list Plex %s: %w", displayKind, err)
	}

	total := len(listing.MediaContainer.Metadata)
	onTotal(total)
	shows := make([]*show, total)
	group, ctx := cmdutil.NewGroupWithContext(ctx, cmdutil.LimitOrDefault(plex.DefaultConcurrentRequests))
	for index, listedShow := range listing.MediaContainer.Metadata {
		group.Go(func() error {
			item, err := loadPlexShow(ctx, client, listedShow.RatingKey, listedShow.Title, displayKind)
			if err != nil {
				return err
			}
			shows[index] = item
			onLoaded(total)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	slices.SortFunc(shows, func(a, b *show) int {
		if a.kind != b.kind {
			return strings.Compare(a.kind, b.kind)
		}
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
	return shows, nil
}

func loadPlexShow(ctx context.Context, client *plex.Service, ratingKey, name, kind string) (*show, error) {
	var metadata struct {
		MediaContainer struct {
			Metadata []struct {
				GUIDs plexGUIDList `json:"Guid"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := client.Get(ctx, "/library/metadata/"+ratingKey, &metadata); err != nil {
		return nil, fmt.Errorf("failed to get Plex metadata for %q: %w", name, err)
	}
	item := &show{
		name:     name,
		kind:     kind,
		episodes: make(map[int]map[int]struct{}),
	}
	if len(metadata.MediaContainer.Metadata) == 0 {
		item.skipped = errors.New("no Plex metadata")
		return item, nil
	}
	item.tmdbID, item.skipped = tmdbIDFromGUIDs(metadata.MediaContainer.Metadata[0].GUIDs)
	if item.skipped != nil {
		return item, nil
	}

	var leaves struct {
		MediaContainer struct {
			Metadata []struct {
				ParentIndex int `json:"parentIndex"`
				Index       int `json:"index"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := client.Get(ctx, "/library/metadata/"+ratingKey+"/allLeaves", &leaves); err != nil {
		return nil, fmt.Errorf("failed to list Plex episodes for %q: %w", name, err)
	}

	for _, episode := range leaves.MediaContainer.Metadata {
		if episode.ParentIndex < 0 || episode.Index < 1 {
			continue
		}
		if item.episodes[episode.ParentIndex] == nil {
			item.episodes[episode.ParentIndex] = make(map[int]struct{})
		}
		item.episodes[episode.ParentIndex][episode.Index] = struct{}{}
	}
	return item, nil
}

func tmdbIDFromGUIDs(guids []plexGUID) (string, error) {
	for _, guid := range guids {
		if !strings.HasPrefix(strings.ToLower(guid.ID), "tmdb://") {
			continue
		}
		id := strings.TrimPrefix(strings.ToLower(guid.ID), "tmdb://")
		if number, err := strconv.Atoi(id); err == nil && number > 0 {
			return id, nil
		}
		return "", fmt.Errorf("invalid TMDB GUID %q", guid.ID)
	}
	return "", fmt.Errorf("no TMDB ID in Plex")
}

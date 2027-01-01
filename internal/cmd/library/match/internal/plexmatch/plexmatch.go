package plexmatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/service/plex"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

// Number of matching files to read at once.
const defaultConcurrentReads = 16

type ShowsKind media.Kind

const (
	ShowsKindAnime  ShowsKind = ShowsKind(media.KindAnime)
	ShowsKindTVShow ShowsKind = ShowsKind(media.KindTVShow)
)

func (k ShowsKind) String() string {
	return string(k)
}

func (k ShowsKind) DisplayText() string {
	switch k {
	case ShowsKindAnime:
		return "anime"
	case ShowsKindTVShow:
		return "TV show"
	default:
		return "unknown"
	}
}

type ShowDetails struct {
	Path  string
	DBIDs []*ID
}

// GetShowsDetails lists the remote shows of the given kind, indexed by folder name.
func GetShowsDetails(ctx context.Context, kind ShowsKind) (map[string]*ShowDetails, error) {
	var configKey string
	switch kind {
	case ShowsKindAnime:
		configKey = config.KeySCPDestAnimesPaths
	case ShowsKindTVShow:
		configKey = config.KeySCPDestTVShowsPaths
	default:
		return nil, fmt.Errorf("unsupported shows kind: %s", kind)
	}

	showsPaths := viper.GetStringSlice(configKey)
	if len(showsPaths) == 0 {
		return nil, fmt.Errorf("%s configuration entry is missing", configKey)
	}

	folders := make(map[string]*ShowDetails)

	for _, showsPath := range showsPaths {
		entries, err := svc.SFTP.Client.ReadDir(showsPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read remote %ss directory %q: %w", kind.DisplayText(), showsPath, err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				folders[entry.Name()] = &ShowDetails{Path: filepath.Join(showsPath, entry.Name())}
			}
		}
	}

	eg, ctx := cmdutil.NewGroupWithContext(ctx, cmdutil.LimitOrDefault(defaultConcurrentReads))
	for _, folder := range folders {
		eg.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			ids, err := readShowMatchingFile(folder.Path)
			if err != nil {
				return err
			}
			folder.DBIDs = ids
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	return folders, nil
}

// readShowMatchingFile returns the IDs of the show in given directory, or none if it has no matching file.
func readShowMatchingFile(showPath string) ([]*ID, error) {
	file, err := svc.SFTP.Client.Open(filepath.Join(showPath, plex.ShowMatchingFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to open matching file in %q: %w", showPath, err)
	}
	defer func() { _ = file.Close() }()

	content, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read matching file in %q: %w", showPath, err)
	}

	return parseMatchingFile(string(content)), nil
}

// parseMatchingFile returns the sorted IDs found in the content of a matching file.
func parseMatchingFile(content string) []*ID {
	var ids []*ID
	for _, match := range matchingFileGUIDRegex.FindAllStringSubmatch(strings.TrimSpace(content), -1) {
		ids = append(ids, &ID{Identifier: match[1], Value: match[2]})
	}
	sortIDs(ids)
	return ids
}

func SortShows(remoteShows []*Show) {
	slices.SortFunc(remoteShows, func(a, b *Show) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

func WriteShowMatchingFile(show *Show, remotePath string) error {
	var content strings.Builder
	for _, id := range show.IDs {
		fmt.Fprintf(&content, "%sid: %s\n", id.Identifier, id.Value)
	}

	remoteFilePath := filepath.Join(remotePath, plex.ShowMatchingFileName)
	remoteFile, err := svc.SFTP.Client.Create(remoteFilePath)
	if err != nil {
		return fmt.Errorf("failed to create matching file %q: %w", remoteFilePath, err)
	}
	_, writeErr := remoteFile.Write([]byte(content.String()))
	closeErr := remoteFile.Close()
	if writeErr != nil {
		return fmt.Errorf("failed to write to matching file %q: %w", remoteFilePath, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("failed to save matching file %q: %w", remoteFilePath, closeErr)
	}

	if err := svc.SFTP.Client.Chmod(remoteFilePath, config.FileMode); err != nil {
		return fmt.Errorf("failed to set permissions for matching file %q: %w", remoteFilePath, err)
	}

	err = svc.SFTP.Client.Chown(
		remoteFilePath,
		viper.GetInt(config.KeySCPChownUID),
		viper.GetInt(config.KeySCPChownGID),
	)
	if err != nil {
		return fmt.Errorf("failed to set ownership for matching file %q: %w", remoteFilePath, err)
	}

	return nil
}

func FetchPlexShows(ctx context.Context, kind ShowsKind) ([]*apiShow, error) {
	var libraryKind plex.LibraryKind
	switch kind {
	case ShowsKindAnime:
		libraryKind = plex.LibraryKindAnimes
	case ShowsKindTVShow:
		libraryKind = plex.LibraryKindTVShows
	default:
		return nil, fmt.Errorf("unsupported shows kind: %s", kind)
	}

	libID, err := plexService().LibraryID(ctx, libraryKind)
	if err != nil {
		return nil, fmt.Errorf("could not get %ss library ID: %w", kind.DisplayText(), err)
	}

	var showList apiShowList
	if err := plexService().Get(ctx, fmt.Sprintf("/library/sections/%d/all", libID), &showList); err != nil {
		return nil, fmt.Errorf("failed to list %ss: %w", kind.DisplayText(), err)
	}

	return showList.MediaContainer.Metadata, nil
}

// GetShowMetadata requests what Plex knows about a show.
func GetShowMetadata(ctx context.Context, ratingKey string) (*apiMetadataResponse, error) {
	var metadata apiMetadataResponse
	if err := plexService().Get(ctx, "/library/metadata/"+ratingKey, &metadata); err != nil {
		return nil, fmt.Errorf("failed to get metadata: %w", err)
	}
	return &metadata, nil
}

// NewShow returns a show ready to be matched, or an error if its metadata is missing something.
func NewShow(title string, response *apiMetadataResponse) (*Show, error) {
	if len(response.MediaContainer.Metadata) == 0 {
		return nil, errors.New("no Plex metadata")
	}
	metadata := response.MediaContainer.Metadata[0]
	show := &Show{Name: title, Description: metadata.Summary}

	for _, guid := range metadata.GUIDs {
		matches := apiGUIDRegex.FindStringSubmatch(guid.ID)
		if matches == nil {
			return nil, fmt.Errorf("unknown ID format %q", guid.ID)
		}
		show.IDs = append(show.IDs, &ID{Identifier: strings.ToLower(matches[1]), Value: matches[2]})
	}
	if len(show.IDs) == 0 {
		return nil, errors.New("no ID in Plex")
	}
	sortIDs(show.IDs)

	if len(metadata.Locations) != 1 {
		return nil, fmt.Errorf("expected exactly one folder in Plex, got %d", len(metadata.Locations))
	}
	show.FolderName = filepath.Base(metadata.Locations[0].Path)

	return show, nil
}

var (
	apiGUIDRegex          = regexp.MustCompile(`^(?<kind>.+)://(?<id>.+)$`)
	matchingFileGUIDRegex = regexp.MustCompile(`(?m)^(?<kind>.+)id:\s+(?<id>.+)$`)
)

type ID struct {
	Identifier string
	Value      string
}

type Show struct {
	Description string
	FolderName  string
	IDs         []*ID
	Name        string
}

type apiShow struct {
	RatingKey string `json:"ratingKey"`
	Title     string `json:"title"`
}

type apiShowList struct {
	MediaContainer struct {
		Metadata []*apiShow `json:"Metadata"`
	} `json:"MediaContainer"`
}

type apiGUID struct {
	ID string `json:"id"`
}

type apiGUIDList []apiGUID

func (g *apiGUIDList) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*g = apiGUIDList{{ID: single}}
		return nil
	}

	var arr []apiGUID
	if err := json.Unmarshal(data, &arr); err == nil {
		*g = arr
		return nil
	}

	return fmt.Errorf("APIGUIDList: unsupported format: %s", string(data))
}

type apiMetadataResponse struct {
	MediaContainer struct {
		Metadata []struct {
			GUIDs     apiGUIDList `json:"Guid"`
			Locations []struct {
				Path string `json:"path"`
			} `json:"Location"`
			Summary string `json:"summary"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

func sortIDs(ids []*ID) {
	slices.SortFunc(ids, func(a, b *ID) int {
		return strings.Compare(strings.ToLower(a.Identifier), strings.ToLower(b.Identifier))
	})
}

// Created on first use because the configuration is not loaded yet at startup.
var plexService = sync.OnceValue(func() *plex.Service {
	return plex.NewService(
		viper.GetString(config.KeyPlexAPIURL),
		viper.GetString(config.KeyPlexAPIToken),
	)
})

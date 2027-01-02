package upload

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/image"
	"github.com/jeremiergz/nas-cli/internal/media"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
)

var (
	animeDesc  = "Upload animes"
	tvShowDesc = "Upload TV shows"
)

func newAnimeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "animes [directory]",
		Aliases: []string{"anime", "ani", "a"},
		Short:   animeDesc,
		Long: animeDesc + `.

Episodes must be named "<name> - S<season>E<episode>.mkv". Their images are "<name>.poster.jpg", "<name>.background.jpg"
and "<name>.S<season>.jpg".`,
		Example: `  nas library upload animes ~/Downloads
  nas library upload animes --delete`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			err := processShows(cmd.Context(), cmd.OutOrStdout(), media.KindAnime)
			if err != nil {
				return err
			}

			return nil
		},
	}

	return cmd
}

func newTVShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tvshows [directory]",
		Aliases: []string{"tvshow", "tv", "t"},
		Short:   tvShowDesc,
		Long: tvShowDesc + `.

Episodes must be named "<name> - S<season>E<episode>.mkv". Their images are "<name>.poster.jpg", "<name>.background.jpg"
and "<name>.S<season>.jpg".`,
		Example: `  nas library upload tvshows ~/Downloads
  nas library upload tvshows --delete`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			err := processShows(cmd.Context(), cmd.OutOrStdout(), media.KindTVShow)
			if err != nil {
				return err
			}

			return nil
		},
	}

	return cmd
}

func processShows(ctx context.Context, out io.Writer, kind media.Kind) error {
	shows, err := media.ListShows(config.WD, []string{util.ExtensionMKV}, false)
	if err != nil {
		return err
	}

	if len(shows) == 0 {
		ui.PrintSuccess("No episode to upload")
		return nil
	}

	remoteShows, err := listRemoteShows(remoteFolders)
	if err != nil {
		return err
	}

	uploads := []*upload{}
	for _, show := range shows {
		var imagesToUpload []*image.Image
		if len(show.Images()) > 0 {
			imagesToUpload = show.Images()
		}
		remoteShowPath, exists := remoteShows[show.Name()]
		showDir := lo.Ternary(exists,
			remoteShowPath,
			filepath.Join(remoteDirWithLowestUsage, show.Name()),
		)

		hasAddedImagesToUpload := false
		for _, season := range show.Seasons() {
			for _, episode := range season.Episodes() {
				uploads = append(uploads, &upload{
					File: episode,
					Destination: filepath.Join(
						showDir,
						episode.Season().Name(),
						episode.Basename(),
					),
					DisplayName: fmt.Sprintf(
						"%s/%s/%s",
						episode.Season().Show().Name(),
						episode.Season().Name(),
						episode.Basename(),
					),
					Title: show.Name(),
				})
				// We only want to add the show's images to the first episode upload to avoid duplicate
				// uploads of the same images for each episode.
				if !hasAddedImagesToUpload && len(imagesToUpload) > 0 {
					uploads[len(uploads)-1].ImageFiles = imagesToUpload
					hasAddedImagesToUpload = true
				}
			}
		}
	}

	err = process(ctx, out, uploads, kind)
	if err != nil {
		return err
	}

	return nil
}

func listRemoteShows(paths []string) (map[string]string, error) {
	shows := map[string]string{}
	for _, path := range paths {
		paths, err := svc.SFTP.Client.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, p := range paths {
			if p.IsDir() {
				shows[p.Name()] = filepath.Join(path, p.Name())
			}
		}
	}
	return shows, nil
}

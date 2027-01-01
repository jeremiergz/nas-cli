package list

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/prompt"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	listDesc           = "List media files"
	flagExtended       bool
	flagOnlyComplete   bool
	flagOnlyIncomplete bool
	flagOnlyPartial    bool
)

const (
	directoryReadRetries      = 3
	initialDirectoryRetryWait = 100 * time.Millisecond
	maxDirectoryRetryWait     = time.Second

	// Number of directories to read at once for a single show, to avoid exhausting the server's file descriptors.
	maxConcurrentReadsPerShow = 8
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   listDesc,
		Long: listDesc + `.

Each movie or show is complete when it has all of its images, partial when some are missing, and incomplete when it has
none of them.`,
		Example: `  nas library list movies
  nas library list tvshows --only-partial --extended`,
		Args: cobra.MaximumNArgs(1),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			err := svc.SFTP.Connect()
			if err != nil {
				return fmt.Errorf("failed to connect to SFTP server: %w", err)
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			selectedOption, err := prompt.SelectMediaType("movies", "tvshows", "animes")
			if err != nil {
				return err
			}

			var subCmd *cobra.Command
			switch selectedOption {
			case "movies":
				subCmd = newMovieCmd()

			case "tvshows":
				subCmd = newTVShowCmd()

			case "animes":
				subCmd = newAnimeCmd()
			default:
				return fmt.Errorf("unknown media type %q", selectedOption)
			}

			fmt.Fprintln(out)

			if err := subCmd.RunE(cmd, args); err != nil {
				return err
			}

			return nil
		},
	}

	cmd.PersistentFlags().BoolVarP(&flagExtended, "extended", "e", false, "display extended information")
	cmd.PersistentFlags().BoolVar(&flagOnlyComplete, "only-complete", false, "list only complete items")
	cmd.PersistentFlags().BoolVar(&flagOnlyIncomplete, "only-incomplete", false, "list only incomplete items")
	cmd.PersistentFlags().BoolVar(&flagOnlyPartial, "only-partial", false, "list only partial items")
	cmd.MarkFlagsMutuallyExclusive("only-complete", "only-incomplete", "only-partial")
	cmd.AddCommand(newAnimeCmd())
	cmd.AddCommand(newMovieCmd())
	cmd.AddCommand(newTVShowCmd())

	return cmd
}

func readDirectoryWithRetry(
	ctx context.Context,
	readDir func(string) ([]fs.FileInfo, error),
	path string,
) ([]fs.FileInfo, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		entries, err := readDir(path)
		if err == nil || !isRetryableDirectoryReadError(err) || attempt >= directoryReadRetries {
			return entries, err
		}

		delay := min(initialDirectoryRetryWait<<attempt, maxDirectoryRetryWait)
		delay += time.Duration(rand.Int64N(int64(delay/4) + 1))

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func isRetryableDirectoryReadError(err error) bool {
	var statusErr *sftp.StatusError
	return errors.As(err, &statusErr) && statusErr.Code == uint32(sftp.ErrSSHFxFailure)
}

func listFolders(ctx context.Context, targets []string) (map[string][]fs.FileInfo, error) {
	mu := sync.Mutex{}

	eg, ctx := cmdutil.NewGroupWithContext(ctx, 0)

	folders := map[string][]fs.FileInfo{}
	for _, folder := range targets {
		eg.Go(func() error {
			entries, err := readDirectoryWithRetry(ctx, svc.SFTP.Client.ReadDir, folder)
			if err != nil {
				return fmt.Errorf("failed to read directory %s: %w", folder, err)
			}
			// Files such as .DS_Store are neither movies nor shows.
			entries = slices.DeleteFunc(entries, func(entry fs.FileInfo) bool {
				return entry.Mode().IsRegular()
			})
			mu.Lock()
			folders[folder] = entries
			mu.Unlock()
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	return folders, nil
}

func sortFiles(episodes []fs.FileInfo) {
	slices.SortFunc(episodes, func(i, j fs.FileInfo) int {
		return cmp.Compare(i.Name(), j.Name())
	})
}

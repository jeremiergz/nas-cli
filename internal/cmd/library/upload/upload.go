package upload

import (
	"context"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/cmd/library/upload/internal/uploader"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/image"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/service/plex"
	"github.com/jeremiergz/nas-cli/internal/service/str"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	uploadDesc  = "Upload media files to library"
	delete      bool
	maxParallel int
	noScan      bool
	yes         bool

	remoteDirWithLowestUsage string
	remoteFolders            []string

	selectedCommand string
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "upload",
		Aliases: []string{"up"},
		Short:   uploadDesc,
		Long: uploadDesc + `.

MKV files of a directory are uploaded to the folder whose storage pool is the least used, or to the folder of their show
if it already exists. They must be named the way "file format" does. An interrupted upload is resumed when running the
same command again.

Images next to the videos are uploaded too, when they have the same name followed by .poster, .background or, for the
seasons of a show, .S<number>.

Plex is then asked to scan the library: after each movie, or once all the episodes of a show are uploaded.`,
		Example: `  nas library upload movies ~/Downloads
  nas library upload tvshows --delete`,
		Args: cobra.MaximumNArgs(1),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			requiredCommands := []string{
				cmdutil.CommandExifTool,
				cmdutil.CommandRsync,
			}
			for _, command := range requiredCommands {
				_, err := exec.LookPath(command)
				if err != nil {
					return fmt.Errorf("command not found: %s", command)
				}
			}

			if cmd.Name() == "upload" {
				var err error
				selectedCommand, err = prompt.SelectMediaType("movies", "tvshows", "animes")
				if err != nil {
					return err
				}
			} else {
				selectedCommand = cmd.Name()
			}

			selectedDir := "."
			if len(args) > 0 {
				selectedDir = args[0]
			}

			err := fsutil.InitializeWorkingDir(selectedDir)
			if err != nil {
				return err
			}

			if viper.GetString(config.KeyNASFQDN) == "" {
				return fmt.Errorf("%s configuration entry is missing", config.KeyNASFQDN)
			}

			// Exit if files/folders retrieved from assets do not exist.
			for _, asset := range args {
				assetPath, _ := filepath.Abs(asset)
				_, err = os.Stat(assetPath)
				if err != nil {
					return fmt.Errorf("%s does not exist", asset)
				}
			}

			err = svc.SFTP.Connect()
			if err != nil {
				return fmt.Errorf("failed to connect to SFTP server: %w", err)
			}

			var foldersKey string
			switch selectedCommand {
			case "animes":
				foldersKey = config.KeySCPDestAnimesPaths

			case "movies":
				foldersKey = config.KeySCPDestMoviesPaths

			case "tvshows":
				foldersKey = config.KeySCPDestTVShowsPaths
			}

			remoteFolders = viper.GetStringSlice(foldersKey)
			if len(remoteFolders) == 0 {
				return fmt.Errorf("%s configuration entry is missing", foldersKey)
			}

			err = setRemoteDiskUsageStats(remoteFolders)
			if err != nil {
				return err
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			var subCmd *cobra.Command
			switch selectedCommand {
			case "movies":
				subCmd = newMovieCmd()

			case "tvshows":
				subCmd = newTVShowCmd()

			case "animes":
				subCmd = newAnimeCmd()
			default:
				return fmt.Errorf("unknown media type %q", selectedCommand)
			}

			fmt.Fprintln(out)

			err := subCmd.RunE(cmd, args)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.PersistentFlags().BoolVarP(&delete, "delete", "d", false, "remove source files after upload")
	cmd.PersistentFlags().IntVarP(&maxParallel, "max-parallel", "p", 1, "maximum number of parallel processes. 0 means --max-concurrent-threads")
	cmd.PersistentFlags().BoolVar(&noScan, "no-scan", false, "do not ask Plex to scan the library")
	cmd.PersistentFlags().BoolVarP(&yes, "yes", "y", false, "automatic yes to prompts")
	cmd.AddCommand(newAnimeCmd())
	cmd.AddCommand(newMovieCmd())
	cmd.AddCommand(newTVShowCmd())

	return cmd
}

// setRemoteDiskUsageStats finds which of given remote paths is on the least used storage pool.
func setRemoteDiskUsageStats(paths []string) error {
	raw, err := svc.SFTP.SendCommands("zpool list")
	if err != nil {
		return fmt.Errorf("unable to get remote disk usage: %w", err)
	}

	pools, err := parsePoolsUsage(string(raw))
	if err != nil {
		return err
	}

	lowestUsage := math.MaxInt
	for _, path := range paths {
		usage, err := getDiskUsage(pools, path)
		if err != nil {
			return err
		}
		if usage < lowestUsage {
			remoteDirWithLowestUsage = path
			lowestUsage = usage
		}
	}

	return nil
}

// Matches a line of "zpool list", whose last percentages are the fragmentation and the used capacity.
var poolUsageRegexp = regexp.MustCompile(`^\s*(?P<Pool>[a-zA-Z0-9-_]+)\s+.+\d+%\s+(?P<Percentage>\d+)%.+$`)

// parsePoolsUsage returns the used capacity of each pool in the output of "zpool list", as a percentage.
func parsePoolsUsage(output string) (map[string]int, error) {
	pools := map[string]int{}
	for line := range strings.Lines(output) {
		matches := poolUsageRegexp.FindStringSubmatch(strings.TrimSpace(line))
		if matches == nil {
			continue
		}
		percentage, err := strconv.Atoi(matches[2])
		if err != nil {
			return nil, fmt.Errorf("could not parse usage percentage: %w", err)
		}
		pools[matches[1]] = percentage
	}
	return pools, nil
}

// getDiskUsage returns the usage of the pool that holds given path. A pool named after one of the path's
// directories is preferred, otherwise the longest pool name found in the path is used.
func getDiskUsage(pools map[string]int, path string) (percentage int, err error) {
	for directory := range strings.SplitSeq(path, "/") {
		if usage, ok := pools[directory]; ok {
			return usage, nil
		}
	}

	bestPool := ""
	for pool := range pools {
		if strings.Contains(path, pool) && len(pool) > len(bestPool) {
			bestPool = pool
		}
	}
	if bestPool == "" {
		return 0, fmt.Errorf("could not find pool for path %s", path)
	}

	return pools[bestPool], nil
}

type upload struct {
	Destination string
	DisplayName string
	File        media.MediaFile
	ImageFiles  []*image.Image
	Title       string // Movie or show that the file belongs to.
}

func process(ctx context.Context, out io.Writer, uploads []*upload, kind media.Kind) error {
	// Group uploads by destination directory so we can ask for a bunch of uploads at once
	// instead of one by one.
	uploadsGroupedByDirName := lo.GroupBy(uploads, func(u *upload) string {
		return filepath.Dir(u.Destination)
	})

	printUploads(out, uploadsGroupedByDirName, kind)

	var p prompt.Prompter
	if yes {
		p = prompt.NewAuto()
	} else {
		p = prompt.NewInteractive()
	}

	if !yes {
		fmt.Fprintln(out)
		name := lo.Ternary(kind == media.KindMovie, "movie", "episode")
		shouldProcess, err := p.Confirm(fmt.Sprintf("Upload %s?", ui.Count(len(uploads), name)), true)
		if err != nil {
			return err
		}
		if !shouldProcess {
			return nil
		}
	}

	fmt.Fprintln(out)

	var imagesToConvert []*image.Image
	for _, upload := range uploads {
		if len(upload.ImageFiles) > 0 {
			imagesToConvert = append(imagesToConvert, upload.ImageFiles...)
		}
	}

	if len(imagesToConvert) > 0 {
		spinner, err := cmdutil.StartSpinner("Processing images...")
		if err != nil {
			return fmt.Errorf("could not start spinner: %w", err)
		}
		defer func() { _ = spinner.Stop() }()

		if err := image.ConvertToRequirements(ctx, imagesToConvert); err != nil {
			return err
		}

		if err := spinner.Stop(); err != nil {
			return fmt.Errorf("could not stop spinner: %w", err)
		}
	}

	padder := str.NewPadder(lo.Map(uploads, func(u *upload, _ int) string { return u.DisplayName }))

	var (
		libraryKind      plex.LibraryKind
		permissionsDepth uint
	)
	switch kind {
	case media.KindAnime:
		libraryKind = plex.LibraryKindAnimes
		permissionsDepth = 2

	case media.KindMovie:
		libraryKind = plex.LibraryKindMovies
		permissionsDepth = 1

	case media.KindTVShow:
		libraryKind = plex.LibraryKindTVShows
		permissionsDepth = 2
	}

	plexService := plex.NewService(viper.GetString(config.KeyPlexAPIURL), viper.GetString(config.KeyPlexAPIToken))
	scans := newScanner(plexService, libraryKind, uploads)

	err := cmdutil.RunWithProgress(out, len(uploads), maxParallel, func(eg *cmdutil.Group, pw progress.Writer) {
		for _, upload := range uploads {
			eg.Go(func() error {
				paddingLength := padder.PaddingLength(upload.DisplayName, 1)
				tracker := &progress.Tracker{
					DeferStart: true,
					Message:    fmt.Sprintf("%s%*s", upload.DisplayName, paddingLength, " "),
					Total:      100,
				}
				pw.AppendTracker(tracker)

				u := uploader.
					New(kind, upload.File, upload.ImageFiles, upload.Destination, !delete, permissionsDepth).
					SetOutput(out).
					SetTracker(tracker)
				err := u.Run(ctx)
				if !noScan {
					scans.uploadDone(ctx, upload.Title, err == nil)
				}
				return err
			})
		}
	})

	// Printing them earlier would break the progress. They are not errors, since the files are uploaded.
	for _, failure := range scans.wait() {
		ui.PrintWarning("%v", failure)
	}

	return err
}

func printUploads(out io.Writer, uploadsGroupedByDirName map[string][]*upload, kind media.Kind) {
	lw := ui.NewTree()
	for _, remoteDirName := range slices.Sorted(maps.Keys(uploadsGroupedByDirName)) {
		uploads := uploadsGroupedByDirName[remoteDirName]

		switch kind {
		case media.KindAnime:
			lw.AppendItem(ui.IconAnime.Title(toShortName(remoteDirName, 2), ui.Count(len(uploads), "episode")))
		case media.KindTVShow:
			lw.AppendItem(ui.IconShow.Title(toShortName(remoteDirName, 2), ui.Count(len(uploads), "episode")))
		case media.KindMovie:
			lw.AppendItem(ui.IconMovie.Title(toShortName(remoteDirName, 1)))
		}

		files := lo.Map(uploads, func(u *upload, _ int) string { return ui.File(u.File.Basename()) })
		width := ui.MaxWidth(files)
		lw.Indent()
		for _, file := range files {
			lw.AppendItem(ui.Pad(file, width) + ui.Destination(remoteDirName+"/"))
		}
		lw.UnIndent()
	}
	fmt.Fprintln(out, lw.Render())
}

func toShortName(remoteDirName string, from int) string {
	parts := strings.Split(remoteDirName, string(filepath.Separator))
	return strings.Join(parts[len(parts)-from:], string(filepath.Separator))
}

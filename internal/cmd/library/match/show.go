package match

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pterm/pterm"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/library/match/internal/plexmatch"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/service/plex"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	animeDesc  = "Match animes"
	tvShowDesc = "Match TV shows"
)

func newAnimeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "animes",
		Aliases: []string{"ani", "a"},
		Short:   animeDesc,
		Long:    animeDesc + ".",
		Example: `  nas library match animes
  nas library match animes --yes`,
		Args: cobra.MaximumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return processShows(cmd.Context(), plexmatch.ShowsKindAnime)
		},
	}
	return cmd
}

func newTVShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tvshows",
		Aliases: []string{"tv", "t"},
		Short:   tvShowDesc,
		Long:    tvShowDesc + ".",
		Example: `  nas library match tvshows
  nas library match tvshows --yes`,
		Args: cobra.MaximumNArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return processShows(cmd.Context(), plexmatch.ShowsKindTVShow)
		},
	}

	return cmd
}

func processShows(ctx context.Context, kind plexmatch.ShowsKind) error {
	spinner, err := cmdutil.StartSpinner("Loading information...")
	if err != nil {
		return fmt.Errorf("could not start spinner: %w", err)
	}
	defer func() { _ = spinner.Stop() }()

	shows, err := plexmatch.FetchPlexShows(ctx, kind)
	if err != nil {
		return fmt.Errorf("could not fetch %ss: %w", kind.DisplayText(), err)
	}

	eg, detailsCtx := cmdutil.NewGroupWithContext(ctx, cmdutil.LimitOrDefault(plex.DefaultConcurrentRequests))
	results := make([]*plexmatch.Show, len(shows))
	// Shows that cannot be matched, which must not prevent from matching the others.
	skipped := make([]error, len(shows))

	for index, show := range shows {
		eg.Go(func() error {
			metadata, err := plexmatch.GetShowMetadata(detailsCtx, show.RatingKey)
			if err != nil {
				return fmt.Errorf("could not get details for %q: %w", show.Title, err)
			}

			results[index], err = plexmatch.NewShow(show.Title, metadata)
			if err != nil {
				skipped[index] = fmt.Errorf("%s skipped: %w", show.Title, err)
			}

			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return fmt.Errorf("could not match %ss: %w", kind.DisplayText(), err)
	}

	results = lo.Compact(results)
	plexmatch.SortShows(results)

	remoteShows, err := plexmatch.GetShowsDetails(ctx, kind)
	if err != nil {
		return fmt.Errorf("could not list remote %s folders: %w", kind.DisplayText(), err)
	}

	if err := spinner.Stop(); err != nil {
		return fmt.Errorf("could not stop spinner: %w", err)
	}

	var p prompt.Prompter
	if yes {
		p = prompt.NewAuto()
	} else {
		p = prompt.NewInteractive()
	}
	hasShowsToMatch := false

	for _, remoteShow := range results {
		remoteShowDetails := remoteShows[remoteShow.FolderName]
		if remoteShowDetails == nil {
			skipped = append(skipped, fmt.Errorf("%s skipped: no remote folder named %q", remoteShow.Name, remoteShow.FolderName))
			continue
		}

		// Ignore if already fully matched.
		if slices.EqualFunc(remoteShowDetails.DBIDs, remoteShow.IDs, func(a, b *plexmatch.ID) bool {
			return a.Identifier == b.Identifier && a.Value == b.Value
		}) {
			continue
		}

		if hasShowsToMatch {
			// Separates the show from the previous one.
			pterm.Println()
		}
		hasShowsToMatch = true
		pterm.Println(formatShow(remoteShow, remoteShowDetails.Path))
		shouldMatch, err := p.Confirm("Match this show?", true)
		if err != nil {
			return err
		}
		if shouldMatch {
			if err := plexmatch.WriteShowMatchingFile(remoteShow, remoteShowDetails.Path); err != nil {
				return fmt.Errorf("could not write matching file for %q: %w", remoteShow.Name, err)
			}
			ui.PrintSuccess("%s matched", remoteShow.Name)
		}
	}
	skipped = lo.Compact(skipped)

	if !hasShowsToMatch {
		ui.PrintSuccess("No show to match")
	} else if len(skipped) > 0 {
		pterm.Println()
	}
	for _, reason := range skipped {
		ui.PrintWarning("%v", reason)
	}

	return nil
}

func formatShow(show *plexmatch.Show, showPath string) string {
	const indent = "   "

	var result strings.Builder
	fmt.Fprintln(&result, ui.IconShow.Title(show.Name, showPath))

	if show.Description != "" {
		description := pterm.DefaultParagraph.WithMaxWidth(100).Sprint(show.Description)
		for line := range strings.SplitSeq(strings.TrimSpace(description), "\n") {
			fmt.Fprintln(&result, indent+pterm.Gray(pterm.Italic.Sprint(line)))
		}
	}

	for _, dbID := range show.IDs {
		fmt.Fprintln(&result, indent+ui.IconLink.Label(strings.ToUpper(dbID.Identifier)+"  "+dbID.Value))
	}

	return result.String()
}

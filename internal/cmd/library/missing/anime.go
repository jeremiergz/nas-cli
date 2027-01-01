package missing

import (
	"github.com/spf13/cobra"
)

var (
	animeDesc = "List missing aired anime episodes"
)

func newAnimeCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "animes",
		Aliases: []string{"anime", "ani", "a"},
		Short:   animeDesc,
		Long:    animeDesc + ".",
		Example: `  nas library missing animes`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return processMissing(cmd, "animes")
		},
	}
}

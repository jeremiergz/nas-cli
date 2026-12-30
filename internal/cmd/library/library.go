package library

import (
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/library/list"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/match"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/missing"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/upload"
	"github.com/jeremiergz/nas-cli/internal/util"
)

var (
	libraryDesc = "Perform Plex library maintenance tasks"
	ownership   string
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "library",
		Aliases: []string{"lib"},
		Short:   libraryDesc,
		Long:    libraryDesc + ".",
		PersistentPreRunE: func(_ *cobra.Command, args []string) error {
			return util.InitOwnership(ownership)
		},
	}

	cmd.PersistentFlags().StringVarP(&ownership, "owner", "o", "", "override default ownership")
	cmd.AddCommand(list.New())
	cmd.AddCommand(match.New())
	cmd.AddCommand(missing.New())
	cmd.AddCommand(upload.New())

	return cmd
}

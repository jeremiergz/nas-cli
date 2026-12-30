package file

import (
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/file/clean"
	"github.com/jeremiergz/nas-cli/internal/cmd/file/format"
	"github.com/jeremiergz/nas-cli/internal/util"
)

var (
	fileDesc  = "Manage media files"
	ownership string
)

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "file",
		Aliases: []string{"f"},
		Short:   fileDesc,
		Long:    fileDesc + ".",
		PersistentPreRunE: func(_ *cobra.Command, args []string) error {
			return util.InitOwnership(ownership)
		},
	}

	cmd.PersistentFlags().StringVarP(&ownership, "owner", "o", "", "override default ownership")
	cmd.AddCommand(clean.New())
	cmd.AddCommand(format.New())

	return cmd
}

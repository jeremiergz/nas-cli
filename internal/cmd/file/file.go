package file

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/file/clean"
	"github.com/jeremiergz/nas-cli/internal/cmd/file/format"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	fileDesc  = "Manage media files"
	ownership string
)

func New() *cobra.Command {
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:     "file",
		Aliases: []string{"f"},
		Short:   fileDesc,
		Long:    fileDesc + ".",
		PersistentPreRunE: func(_ *cobra.Command, args []string) error {
			if cmdutil.DebugMode {
				fmt.Fprintf(cmd.OutOrStdout(), "%s PersistentPreRunE\n", cmd.CommandPath())
			}

			err := cmdutil.CallParentPersistentPreRunE(cmd, args)
			if err != nil {
				return err
			}

			err = util.InitOwnership(ownership)
			if err != nil {
				return err
			}

			return nil
		},
	}

	cmd.PersistentFlags().StringVarP(&ownership, "owner", "o", "", "override default ownership")
	cmd.AddCommand(clean.New())
	cmd.AddCommand(format.New())

	return cmd
}

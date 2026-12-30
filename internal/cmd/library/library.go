package library

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/library/list"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/match"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/missing"
	"github.com/jeremiergz/nas-cli/internal/cmd/library/upload"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	libraryDesc = "Perform Plex library maintenance tasks"
	ownership   string
)

func New() *cobra.Command {
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:     "library",
		Aliases: []string{"lib"},
		Short:   libraryDesc,
		Long:    libraryDesc + ".",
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
	cmd.AddCommand(list.New())
	cmd.AddCommand(match.New())
	cmd.AddCommand(missing.New())
	cmd.AddCommand(upload.New())

	return cmd
}

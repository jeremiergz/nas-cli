package subtitle

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/clean"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/extract"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/merge"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	subtitleDesc = "Use tools to manage subtitles"
	ownership    string
)

func New() *cobra.Command {
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:     "subtitle",
		Aliases: []string{"sub"},
		Short:   subtitleDesc,
		Long:    subtitleDesc + ".",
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
	cmd.AddCommand(extract.New())
	cmd.AddCommand(merge.New())
	cmd.AddCommand(sync.New())

	return cmd
}

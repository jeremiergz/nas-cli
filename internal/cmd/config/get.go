package config

import (
	"fmt"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
)

var (
	getDesc = "Get configuration entry value"
)

func newGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: getDesc,
		Long: getDesc + `.

Folder lists are printed with one folder per line. Secrets are printed in full.`,
		Example: `  nas config get ssh.port
  nas config get scp.dest.moviespaths`,
		ValidArgs: config.OrderedKeys,
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Nothing is printed for an empty value, as it would look like a second blank line at the end of the output.
			for _, value := range lo.Compact(config.Values(args[0])) {
				fmt.Fprintln(cmd.OutOrStdout(), value)
			}

			return nil
		},
	}

	return cmd
}

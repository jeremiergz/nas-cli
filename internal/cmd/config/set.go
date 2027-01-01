package config

import (
	"cmp"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/ui"
)

var (
	setDesc = "Set configuration entry"
)

func newSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <key> <value>...",
		Short: setDesc,
		Long: setDesc + `.

Only folder lists take several values, which replace all the previous ones. An empty value empties them.`,
		Example: `  nas config set ssh.port 2222
  nas config set term.refreshinterval 500ms
  nas config set scp.dest.moviespaths "/mnt/tank/My Movies" /mnt/backup/Movies`,
		ValidArgs: config.OrderedKeys,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.MinimumNArgs(2)(cmd, args); err != nil {
				return err
			}
			if err := cobra.OnlyValidArgs(cmd, args[:1]); err != nil {
				return err
			}
			if !config.IsList(args[0]) {
				return cobra.ExactArgs(2)(cmd, args)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]
			if err := config.Set(key, args[1:]...); err != nil {
				return err
			}
			if err := config.Save(); err != nil {
				return err
			}

			ui.PrintSuccess("%s  %s", key, ui.Details(cmp.Or(config.Display(key), "empty")))

			return nil
		},
	}

	return cmd
}

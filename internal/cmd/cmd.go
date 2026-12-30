package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	startTime = time.Now()
)

var (
	desc = "CLI application for managing my NAS"
)

func init() {
	// Run the hooks of every parent command, from the root to the called command.
	cobra.EnableTraverseRunHooks = true
}

func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   config.AppName,
		Short: desc,
		Long:  desc + ".",
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			// Arguments are valid from here on, so errors no longer come from a misuse of the command.
			cmd.SilenceUsage = true

			if cmdutil.DebugMode {
				fmt.Fprintf(cmd.OutOrStdout(), "%s PersistentPreRun\n", cmd.CommandPath())
			}
		},
		PersistentPostRun: func(cmd *cobra.Command, args []string) {
			if cmdutil.DebugMode {
				out := cmd.OutOrStdout()
				fmt.Fprintln(out)

				called := strings.Join(strings.Split(cmd.CommandPath(), " ")[1:], " ")
				fmt.Fprintln(out, "Command called:", called)
				fmt.Fprintln(out, "Execution time:", time.Since(startTime))
			}
		},
	}

	cmd.PersistentFlags().BoolVar(&cmdutil.DebugMode, "debug", false, "enable debug mode")
	cmd.PersistentFlags().IntVar(&cmdutil.MaxConcurrentGoroutines, "max-concurrent-threads", 0, "maximum number of concurrent threads (default depends on the command)")

	return cmd
}

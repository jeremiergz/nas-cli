package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pterm/pterm"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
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
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// Arguments are valid from here on, so errors no longer come from a misuse of the command.
			cmd.SilenceUsage = true
			// Execute prints them, except when leaving a prompt.
			cmd.SilenceErrors = true

			if config.ErrLoad != nil {
				return config.ErrLoad
			}

			if cmdutil.DebugMode {
				fmt.Fprintf(cmd.OutOrStdout(), "%s PersistentPreRun\n", cmd.CommandPath())
			}

			return nil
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
	cmd.PersistentFlags().BoolFunc("no-color", "disable colors", func(value string) error {
		noColor, err := strconv.ParseBool(value)
		if noColor {
			pterm.DisableColor()
			// Its color was set before reading flags.
			cmd.SetErrPrefix(pterm.RemoveColorFromString(cmd.ErrPrefix()))
		}
		return err
	})

	return cmd
}

// Execute runs the called command, and ends its output.
func Execute(ctx context.Context, rootCmd *cobra.Command) error {
	called, err := rootCmd.ExecuteContextC(ctx)

	toPrint := err
	if ctx.Err() != nil || errors.Is(err, prompt.ErrInterrupted) {
		// The user knows why the command stopped, but not that files were left out of place.
		toPrint = errors.Join(restoreErrors(err)...)
	}
	if toPrint != nil && called.SilenceErrors {
		// There is one line per failed task, aligned after the icon.
		rootCmd.PrintErrln(rootCmd.ErrPrefix(), strings.ReplaceAll(toPrint.Error(), "\n", "\n   "))
	}

	if !hasPrintedUsage(called, err) {
		cmdutil.EndOutput(err != nil)
	}

	return err
}

// restoreErrors returns every [fsutil.RestoreError] that an error is made of.
func restoreErrors(err error) []error {
	switch err := err.(type) {
	case *fsutil.RestoreError:
		return []error{err}
	case interface{ Unwrap() error }:
		return restoreErrors(err.Unwrap())
	case interface{ Unwrap() []error }:
		return lo.FlatMap(err.Unwrap(), func(err error, _ int) []error { return restoreErrors(err) })
	}
	return nil
}

// hasPrintedUsage reports whether Cobra printed the usage because of an error, which already ends with a blank line.
// An unknown command is not marked as called, and only gets a hint.
func hasPrintedUsage(called *cobra.Command, err error) bool {
	return err != nil && called.CalledAs() != "" && !called.SilenceUsage
}

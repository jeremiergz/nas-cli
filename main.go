package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/cmd"
	"github.com/jeremiergz/nas-cli/internal/cmd/completion"
	"github.com/jeremiergz/nas-cli/internal/cmd/config"
	"github.com/jeremiergz/nas-cli/internal/cmd/file"
	"github.com/jeremiergz/nas-cli/internal/cmd/info"
	"github.com/jeremiergz/nas-cli/internal/cmd/library"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle"
	"github.com/jeremiergz/nas-cli/internal/cmd/version"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

func main() {
	os.Exit(run())
}

func run() int {
	defer cmdutil.ExitOnPanic()

	pterm.DefaultInteractiveTextInput.TextStyle = pterm.NewStyle()

	pterm.Error.Prefix = pterm.Prefix{Text: " " + cmdutil.SymbolError, Style: pterm.NewStyle(pterm.FgRed)}
	pterm.Error.MessageStyle = pterm.NewStyle()

	pterm.Info.Prefix = pterm.Prefix{Text: " " + cmdutil.SymbolInfo, Style: pterm.NewStyle(pterm.FgYellow)}
	pterm.Info.MessageStyle = pterm.NewStyle()

	pterm.Success.Prefix = pterm.Prefix{Text: " " + cmdutil.SymbolSuccess, Style: pterm.NewStyle(pterm.FgGreen)}
	pterm.Success.MessageStyle = pterm.NewStyle()

	pterm.Warning.Prefix = pterm.Prefix{Text: " " + cmdutil.SymbolWarning, Style: pterm.NewStyle(pterm.FgYellow)}
	pterm.Warning.MessageStyle = pterm.NewStyle()

	pterm.DefaultSpinner.RemoveWhenDone = true
	pterm.DefaultSpinner.Style = pterm.NewStyle(pterm.FgBlue)
	pterm.DefaultSpinner.MessageStyle = pterm.NewStyle(pterm.FgGray)

	pterm.DefaultInteractiveConfirm.SuffixStyle = pterm.NewStyle(pterm.FgGray)
	pterm.DefaultInteractiveConfirm.TextStyle = pterm.NewStyle()

	pterm.DefaultInteractiveSelect.OptionStyle = pterm.NewStyle()
	pterm.DefaultInteractiveSelect.SelectedOptionStyle = pterm.NewStyle(pterm.FgBlue, pterm.Bold)
	pterm.DefaultInteractiveSelect.SelectorStyle = pterm.NewStyle(pterm.FgBlue)
	pterm.DefaultInteractiveSelect.TextStyle = pterm.NewStyle()

	rootCmd := cmd.New()
	rootCmd.SetErrPrefix(pterm.Error.GetFormattedPrefix())
	rootCmd.AddCommand(completion.New())
	rootCmd.AddCommand(config.New())
	rootCmd.AddCommand(file.New())
	rootCmd.AddCommand(info.New())
	rootCmd.AddCommand(library.New())
	rootCmd.AddCommand(subtitle.New())
	rootCmd.AddCommand(version.New())

	// The first interrupt cancels running commands so they can clean up (e.g. restore merged files).
	// Once cancelled, a second interrupt terminates the process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Closing the terminal also cancels, except with nohup. This one is never reset,
	// as the system and the shell may both send it.
	if !signal.Ignored(syscall.SIGHUP) {
		var stopHangup context.CancelFunc
		ctx, stopHangup = signal.NotifyContext(ctx, syscall.SIGHUP)
		defer stopHangup()
	}
	context.AfterFunc(ctx, func() {
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
		stop()

		sig := <-interrupts
		if sig == os.Interrupt {
			// The terminal shows ^C without a line break, so its line has to be ended first.
			cmdutil.EndOutput(true)
		}
		cmdutil.EndOutput(true)

		code := 1
		if number, ok := sig.(syscall.Signal); ok {
			code = 128 + int(number)
		}
		os.Exit(code)
	})

	// Runs on every exit path, including failed commands, so connections are always closed.
	defer func() { _ = svc.SFTP.Disconnect() }()

	pterm.SetDefaultOutput(rootCmd.OutOrStdout())

	if err := cmd.Execute(ctx, rootCmd); err != nil {
		return 1
	}

	return 0
}

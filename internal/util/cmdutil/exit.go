package cmdutil

import (
	"fmt"
	"os"
	"runtime/debug"

	"golang.org/x/term"
)

// Exit code of a panic that is not recovered.
const exitCodePanic = 2

// EndOutput prints the blank line that separates the output from the next shell prompt. Nothing is printed when the
// output is redirected, as another program may read it.
func EndOutput(failed bool) {
	switch {
	case term.IsTerminal(int(os.Stdout.Fd())):
		fmt.Fprintln(os.Stdout)
	case failed && term.IsTerminal(int(os.Stderr.Fd())):
		// Only the error is visible.
		fmt.Fprintln(os.Stderr)
	}
}

// ExitOnPanic must be deferred. It exits as an unrecovered panic would, but also ends the output. A panic can only be
// recovered in its own goroutine, so each of them needs it.
func ExitOnPanic() {
	if r := recover(); r != nil {
		fmt.Fprintf(os.Stderr, "panic: %v\n\n%s", r, debug.Stack())
		EndOutput(true)
		os.Exit(exitCodePanic)
	}
}

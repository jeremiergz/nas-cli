package cmdutil

import (
	"fmt"
	"os"

	"github.com/jedib0t/go-pretty/v6/text"

	"github.com/jeremiergz/nas-cli/internal/ui"
)

// EraseInterrupt erases the line of the cursor, where the terminal shows ^C without a line break. What is printed next,
// such as the shell prompt, would otherwise come after it.
func EraseInterrupt() {
	for _, out := range []*os.File{os.Stdout, os.Stderr} {
		if ui.IsTerminal(out) {
			fmt.Fprint(out, "\r"+text.EraseLine.Sprint())
			return
		}
	}
}

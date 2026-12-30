package cmd_test

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jeremiergz/nas-cli/internal/cmd"
	"github.com/jeremiergz/nas-cli/internal/cmd/file"
	"github.com/jeremiergz/nas-cli/internal/cmd/library"
	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle"
)

// An invalid --owner value must be rejected before the command does anything else,
// which proves that ownership is initialized whatever the depth of the called command.
func Test_Initializes_Ownership_For(t *testing.T) {
	commands := []string{
		"file clean",
		"file format",
		"file format movies",
		"file format shows",
		"library match",
		"library match movies",
		"library missing",
		"library upload",
		"library upload movies",
		"subtitle clean",
		"subtitle extract",
		"subtitle merge",
		"subtitle sync",
	}

	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			rootCmd := cmd.New()
			rootCmd.AddCommand(file.New(), library.New(), subtitle.New())
			rootCmd.SetOut(io.Discard)
			rootCmd.SetErr(io.Discard)
			rootCmd.SetArgs(append(strings.Fields(command), "--owner", "!"))

			err := rootCmd.ExecuteContext(t.Context())

			assert.ErrorContains(t, err, "ownership must be expressed as")
		})
	}
}

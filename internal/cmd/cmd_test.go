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
		"library list",
		"library list movies",
		"library match",
		"library match tvshows",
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

func Test_Usage_Is_Only_Printed_For_Invalid_Arguments(t *testing.T) {
	tests := map[string]struct {
		args      []string
		wantUsage bool
	}{
		"unknown flag":  {args: []string{"file", "clean", "--unknown"}, wantUsage: true},
		"runtime error": {args: []string{"file", "clean", "--owner", "!"}, wantUsage: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			out := new(strings.Builder)
			rootCmd := cmd.New()
			rootCmd.AddCommand(file.New())
			rootCmd.SetOut(out)
			rootCmd.SetErr(out)
			rootCmd.SetArgs(tt.args)

			err := rootCmd.ExecuteContext(t.Context())

			assert.Error(t, err)
			assert.Equal(t, tt.wantUsage, strings.Contains(out.String(), "Usage:"))
		})
	}
}

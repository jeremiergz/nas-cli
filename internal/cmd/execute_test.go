package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/prompt"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

// The shell is the one that separates its prompt from the output.
func Test_Execute_Does_Not_End_Output_With_A_Blank_Line(t *testing.T) {
	tests := map[string][]string{
		"success":              {"run"},
		"runtime error":        {"run", "fail"},
		"help":                 {"--help"},
		"help of command":      {"run", "--help"},
		"unknown command":      {"unknown"},
		"unknown flag":         {"run", "--unknown"},
		"unknown flag of root": {"--unknown"},
		"too many arguments":   {"run", "a", "b"},
	}

	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			out := new(strings.Builder)
			rootCmd := New()
			rootCmd.AddCommand(&cobra.Command{
				Use:  "run",
				Args: cobra.MaximumNArgs(1),
				RunE: func(cmd *cobra.Command, args []string) error {
					if len(args) > 0 {
						return errors.New("failed")
					}
					cmd.Println("done")
					return nil
				},
			})
			rootCmd.SetOut(out)
			rootCmd.SetErr(out)
			rootCmd.SetArgs(args)

			_ = Execute(t.Context(), rootCmd)

			assert.Regexp(t, `[^\n]\n$`, out.String())
		})
	}
}

func Test_Fails_When_Configuration_Cannot_Be_Loaded(t *testing.T) {
	previousDir := config.Dir
	config.Dir = t.TempDir()
	// Other tests also add their directory to the ones that are searched.
	viper.Reset()
	t.Cleanup(func() {
		config.Dir, config.ErrLoad = previousDir, nil
		viper.Reset()
	})
	path := filepath.Join(config.Dir, config.Filename)
	require.NoError(t, os.WriteFile(path, []byte("invalid: ["), 0o600))

	hasRun := false
	rootCmd := New()
	rootCmd.AddCommand(&cobra.Command{Use: "run", Run: func(*cobra.Command, []string) { hasRun = true }})
	rootCmd.SetOut(io.Discard)
	rootCmd.SetErr(io.Discard)
	rootCmd.SetArgs([]string{"run"})

	assert.ErrorContains(t, rootCmd.ExecuteContext(t.Context()), "could not read configuration file")
	assert.False(t, hasRun)
}

func Test_Execute_Prints_Errors(t *testing.T) {
	tests := map[string]struct {
		err  error
		want string
	}{
		"failure":          {err: errors.New("failed"), want: "! failed\n"},
		"several failures": {err: errors.Join(errors.New("a"), errors.New("b")), want: "! a\n   b\n"},
		"leaving a prompt": {err: fmt.Errorf("could not ask: %w", prompt.ErrInterrupted), want: ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			out := new(strings.Builder)
			rootCmd := New()
			rootCmd.AddCommand(&cobra.Command{Use: "run", RunE: func(*cobra.Command, []string) error { return tt.err }})
			rootCmd.SetErrPrefix("!")
			rootCmd.SetErr(out)
			rootCmd.SetArgs([]string{"run"})

			require.ErrorIs(t, Execute(t.Context(), rootCmd), tt.err)
			assert.Equal(t, tt.want, out.String())
		})
	}
}

func Test_Execute_Only_Prints_Files_Left_Out_Of_Place_When_Interrupted(t *testing.T) {
	dir := t.TempDir()
	restoreErr := fsutil.Restore(filepath.Join(dir, "a.mkv"), filepath.Join(dir, "_a.mkv.bak"))
	require.Error(t, restoreErr)
	otherRestoreErr := fsutil.Restore(filepath.Join(dir, "b.mkv"), filepath.Join(dir, "_b.mkv.bak"))
	killed := errors.New("signal: interrupt")

	tests := map[string]struct {
		err  error
		want string
	}{
		"files restored": {err: fmt.Errorf("failed to merge: %w", killed), want: ""},
		"files not restored": {
			err:  errors.Join(fmt.Errorf("failed: %w", errors.Join(killed, restoreErr)), killed, otherRestoreErr),
			want: "! " + restoreErr.Error() + "\n   " + otherRestoreErr.Error() + "\n",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			out := new(strings.Builder)
			rootCmd := New()
			rootCmd.AddCommand(&cobra.Command{Use: "run", RunE: func(*cobra.Command, []string) error {
				cancel()
				return tt.err
			}})
			rootCmd.SetErrPrefix("!")
			rootCmd.SetErr(out)
			rootCmd.SetArgs([]string{"run"})

			require.ErrorIs(t, Execute(ctx, rootCmd), tt.err)
			assert.Equal(t, tt.want, out.String())
		})
	}
}

func Test_No_Color_Removes_All_Colors(t *testing.T) {
	tests := map[string]struct {
		args       []string
		wantColors bool
	}{
		"by default":     {args: []string{"run"}, wantColors: true},
		"before command": {args: []string{"--no-color", "run"}},
		"after command":  {args: []string{"run", "--no-color"}},
		"explicitly off": {args: []string{"run", "--no-color=false"}, wantColors: true},
		"with a mistake": {args: []string{"--no-color", "run", "--unknown"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pterm.EnableColor()
			t.Cleanup(pterm.EnableColor)
			out := new(strings.Builder)
			rootCmd := New()
			rootCmd.AddCommand(&cobra.Command{Use: "run", RunE: func(cmd *cobra.Command, _ []string) error {
				tree := ui.NewTree()
				tree.AppendItem(ui.IconMovie.Title("Movie", "details"))
				cmd.Println(tree.Render())
				return errors.New("failed")
			}})
			rootCmd.SetErrPrefix(ui.IconError.String())
			rootCmd.SetOut(out)
			rootCmd.SetErr(out)
			rootCmd.SetArgs(tt.args)

			require.Error(t, Execute(t.Context(), rootCmd))
			assert.Contains(t, out.String(), "\uf057")
			assert.Equal(t, tt.wantColors, strings.Contains(out.String(), "\x1b["), "%q", out)
		})
	}
}

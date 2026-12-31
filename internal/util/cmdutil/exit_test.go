package cmdutil

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The panic exits the process, so it has to happen in another one.
func Test_Group_Exits_When_A_Task_Panics(t *testing.T) {
	const env = "NAS_CLI_TEST_PANIC"
	if os.Getenv(env) != "" {
		eg := NewGroup(0)
		eg.Go(func() error { panic("broken task") })
		_ = eg.Wait()
		return
	}

	test := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
	test.Env = append(os.Environ(), env+"=1")
	output, err := test.CombinedOutput()

	assert.Error(t, err)
	assert.Equal(t, exitCodePanic, test.ProcessState.ExitCode())
	assert.Contains(t, string(output), "panic: broken task")
	assert.Contains(t, string(output), t.Name(), "the stack must show where the panic comes from")
}

package config

import (
	"bytes"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"

	"github.com/jeremiergz/nas-cli/internal/cmd"
	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_Config_Get(t *testing.T) {
	tempDir := t.TempDir()
	config.Dir = tempDir

	rootCMD := cmd.New()
	rootCMD.AddCommand(New())

	output := new(bytes.Buffer)
	rootCMD.SetOut(output)
	rootCMD.SetErr(output)
	rootCMD.SetArgs([]string{"config", "get", config.KeySSHUser})

	err := rootCMD.Execute()
	assert.NoError(t, err)

	currentUser, _ := user.Current()

	assert.Equal(t, fmt.Sprintf("%s\n", currentUser.Username), output.String())
	_, err = os.Stat(filepath.Join(tempDir, config.Filename))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func Test_Config_Get_Ignores_Environment(t *testing.T) {
	config.Dir = t.TempDir()
	viper.Reset()
	t.Cleanup(viper.Reset)
	// Set by all terminals, and is not about the "term" entries.
	t.Setenv("TERM", "xterm-256color")

	rootCMD := cmd.New()
	rootCMD.AddCommand(New())
	output := new(bytes.Buffer)
	rootCMD.SetOut(output)
	rootCMD.SetArgs([]string{"config", "get", config.KeyTermRefreshInterval})

	assert.NoError(t, rootCMD.Execute())
	assert.Equal(t, "1s\n", output.String())
}

func Test_Config_Get_Prints_Nothing_When_Empty(t *testing.T) {
	config.Dir = t.TempDir()
	viper.Reset()
	t.Cleanup(viper.Reset)

	for _, key := range []string{config.KeyParakeetModel, config.KeySCPDestMoviesPaths} {
		t.Run(key, func(t *testing.T) {
			rootCMD := cmd.New()
			rootCMD.AddCommand(New())
			output := new(bytes.Buffer)
			rootCMD.SetOut(output)
			rootCMD.SetArgs([]string{"config", "get", key})

			assert.NoError(t, rootCMD.Execute())
			assert.Empty(t, output.String())
		})
	}
}

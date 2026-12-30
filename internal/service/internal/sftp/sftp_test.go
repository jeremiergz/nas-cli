package sftp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Disconnect_Is_Safe_When_Not_Connected(t *testing.T) {
	assert.NoError(t, New().Disconnect())
}

func Test_SendCommands_Returns_Error_When_Not_Connected(t *testing.T) {
	_, err := New().SendCommands("zpool list")
	assert.ErrorContains(t, err, "not connected")
}

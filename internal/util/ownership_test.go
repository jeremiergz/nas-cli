package util

import (
	"os/user"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_InitOwnership_Defaults_To_Current_User(t *testing.T) {
	current, err := user.Current()
	require.NoError(t, err)

	require.NoError(t, InitOwnership(""))

	uid, _ := strconv.Atoi(current.Uid)
	assert.Equal(t, uid, config.UID)
}

func Test_InitOwnership_Accepts_User_With_Dots_And_Dashes(t *testing.T) {
	current, err := user.Current()
	require.NoError(t, err)

	assert.NoError(t, InitOwnership(current.Username+":"))
}

func Test_InitOwnership_Rejects_Invalid_Names(t *testing.T) {
	assert.ErrorContains(t, InitOwnership("bad name!"), "ownership must be expressed as")
	assert.ErrorContains(t, InitOwnership("root:bad group"), "ownership must be expressed as")
}

func Test_InitOwnership_Reports_Unknown_User(t *testing.T) {
	assert.ErrorContains(t, InitOwnership("no-such-user-nas-cli"), "could not find user")
}

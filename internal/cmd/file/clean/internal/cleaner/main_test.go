package cleaner

import (
	"os"
	"testing"

	"github.com/jeremiergz/nas-cli/internal/util"
)

// TestMain sets the file owner to the current user, as the CLI does before running commands.
func TestMain(m *testing.M) {
	if err := util.InitOwnership(""); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

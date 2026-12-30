package uploader

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_GetRsyncProgress_Returns_Latest(t *testing.T) {
	output := "movie.mkv\n     32,768   0%    0.00kB/s    0:00:00\r  9,437,184  45%    8.99MB/s    0:00:01\r"

	progress, err := getRsyncProgress(output)
	assert.NoError(t, err)
	assert.Equal(t, 45, progress)

	_, err = getRsyncProgress("sending incremental file list")
	assert.Error(t, err)
}

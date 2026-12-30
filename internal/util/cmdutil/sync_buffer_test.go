package cmdutil

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_SyncBuffer_Can_Be_Read_While_Written(t *testing.T) {
	buffer := &SyncBuffer{}
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 100 {
			_, _ = fmt.Fprintf(buffer, "progress %d%%\n", i)
		}
	})
	for range 100 {
		_ = buffer.String()
		_ = buffer.Unread()
	}
	wg.Wait()
}

func Test_SyncBuffer_Unread_Only_Returns_New_Output(t *testing.T) {
	buffer := &SyncBuffer{}
	_, _ = fmt.Fprint(buffer, "abc")
	assert.Equal(t, "abc", buffer.Unread())
	assert.Empty(t, buffer.Unread())

	_, _ = fmt.Fprint(buffer, "def")
	assert.Equal(t, "def", buffer.Unread())
	assert.Equal(t, "abcdef", buffer.String())
}

func Test_SyncBuffer_Messages_Keeps_Errors_Already_Read(t *testing.T) {
	buffer := &SyncBuffer{}
	_, _ = fmt.Fprint(buffer, "#GUI#progress 10%\r\n#GUI#error The file is corrupt.\n     32,768   5%    1.2MB/s\r\n")
	_ = buffer.Unread()

	assert.Equal(t, "#GUI#error The file is corrupt.", buffer.Messages())
}

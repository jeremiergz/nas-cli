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
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 100 {
			fmt.Fprintf(buffer, "progress %d%%\n", i)
		}
	}()
	for range 100 {
		_ = buffer.String()
		_ = buffer.StringAndReset()
	}
	wg.Wait()
}

func Test_SyncBuffer_StringAndReset_Clears_Content(t *testing.T) {
	buffer := &SyncBuffer{}
	buffer.Write([]byte("abc"))

	assert.Equal(t, "abc", buffer.StringAndReset())
	assert.Empty(t, buffer.String())
}

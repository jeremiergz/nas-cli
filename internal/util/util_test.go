package util

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRemoveDiacriticsConcurrent(t *testing.T) {
	var workers sync.WaitGroup

	for range 8 {
		workers.Go(func() {
			for range 1000 {
				if got := RemoveDiacritics("The Offîce"); got != "The Office" {
					t.Errorf("RemoveDiacritics() = %q, want %q", got, "The Office")
				}
			}
		})
	}

	workers.Wait()
}

func Test_SortAlphabetically_Ignores_Case(t *testing.T) {
	list := []string{"beta", "Gamma", "Alpha"}
	SortAlphabetically(list)
	assert.Equal(t, []string{"Alpha", "beta", "Gamma"}, list)
}

func Test_ErrorFromStrings_Has_No_Trailing_Line_Break(t *testing.T) {
	err := ErrorFromStrings(errors.New("failed"), "first\nsecond\r\n", "\n", "", "third\n")
	assert.EqualError(t, err, "failed\nfirst\nsecond\nthird")
}

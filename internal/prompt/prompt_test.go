package prompt

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_AutoPrompter_Accepts_Everything(t *testing.T) {
	p := NewAuto()

	confirmed, err := p.Confirm("Process?", false)
	assert.NoError(t, err)
	assert.True(t, confirmed)

	value, err := p.Input("Name", "default")
	assert.NoError(t, err)
	assert.Equal(t, "default", value)

	selected, err := p.Select("Pick", []string{"first", "second"}, "second")
	assert.NoError(t, err)
	assert.Equal(t, "second", selected)
}

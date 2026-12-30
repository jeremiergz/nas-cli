package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_ToTitleCase_Capitalizes_Each_Word(t *testing.T) {
	assert.Equal(t, "The Lord Of The Rings", ToTitleCase("the lord of  the rings"))
}

func Test_ToTitleCase_Handles_Multibyte_First_Letters(t *testing.T) {
	assert.Equal(t, "Élan Été", ToTitleCase("élan été"))
}

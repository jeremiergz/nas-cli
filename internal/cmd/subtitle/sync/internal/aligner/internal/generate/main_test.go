package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testDictionary = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE TEI SYSTEM "freedict-P5.dtd">
<TEI xmlns="http://www.tei-c.org/ns/1.0"><text><body>
  <entry>
    <form><orth>House</orth><pron>/haʊs/</pron></form>
    <sense>
      <cit type="trans" xml:lang="fr"><quote>maison</quote><quote>pâté de maisons</quote></cit>
      <sense><def>building</def><cit type="trans"><quote> Résidence </quote></cit></sense>
      <cit type="example"><quote>exemple</quote></cit>
    </sense>
  </entry>
  <entry><form><orth>of</orth></form><sense><cit type="trans"><quote>dans</quote></cit></sense></entry>
</body></text></TEI>`

func Test_Parse_Returns_Single_Words(t *testing.T) {
	pairs, err := parse(strings.NewReader(testDictionary))

	require.NoError(t, err)
	assert.Equal(t, []pair{{"house", "maison"}, {"house", "résidence"}}, pairs)
}

func Test_Parse_Rejects_Incomplete_Files(t *testing.T) {
	_, err := parse(strings.NewReader(testDictionary[:len(testDictionary)-20]))
	assert.Error(t, err)
}

func Test_Write_Sorts_Words(t *testing.T) {
	buffer := new(bytes.Buffer)
	require.NoError(t, write(buffer, map[string][]string{"money": {"argent"}, "friend": {"copain", "ami", "copain"}}))

	reader, err := gzip.NewReader(buffer)
	require.NoError(t, err)
	content, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, "friend\tami copain\nmoney\targent\n", string(content))
}

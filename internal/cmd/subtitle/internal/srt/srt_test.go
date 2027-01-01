package srt

import (
	"encoding/binary"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Parse_Reads_Cues(t *testing.T) {
	cues, err := Parse([]byte("\ufeff1\r\n00:00:01,500 --> 00:00:03,000 X1:10\r\n<i>Hello</i>\r\n\r\nthere\r\n\r\n" +
		"2\r\n01:02:03.004 --> 01:02:05,006\r\n42\r\n"))

	require.NoError(t, err)
	assert.Equal(t, []Cue{
		{Start: 1500 * time.Millisecond, End: 3 * time.Second, Position: " X1:10", Text: "<i>Hello</i>\n\nthere"},
		{
			Start: time.Hour + 2*time.Minute + 3*time.Second + 4*time.Millisecond,
			End:   time.Hour + 2*time.Minute + 5*time.Second + 6*time.Millisecond,
			Text:  "42",
		},
	}, cues)
}

func Test_Parse_Decodes_Text(t *testing.T) {
	tests := map[string]string{
		"UTF-8":                        "1\n00:00:01,000 --> 00:00:02,000\nDéjà",
		"Windows-1252":                 "1\n00:00:01,000 --> 00:00:02,000\nD\xe9j\xe0",
		"UTF-8 with a byte order mark": "\ufeff1\n00:00:01,000 --> 00:00:02,000\nDéjà",
		"UTF-16 little-endian":         "\xff\xfe" + utf16Text("1\n00:00:01,000 --> 00:00:02,000\nDéjà", false),
		"UTF-16 big-endian":            "\xfe\xff" + utf16Text("1\n00:00:01,000 --> 00:00:02,000\nDéjà", true),
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			cues, err := Parse([]byte(content))

			require.NoError(t, err)
			assert.Equal(t, "Déjà", cues[0].Text)
		})
	}
}

func utf16Text(text string, bigEndian bool) string {
	var encoded []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		if bigEndian {
			encoded = binary.BigEndian.AppendUint16(encoded, unit)
		} else {
			encoded = binary.LittleEndian.AppendUint16(encoded, unit)
		}
	}
	return string(encoded)
}

func Test_Parse_Keeps_Valid_Text_Of_Damaged_Files(t *testing.T) {
	cues, err := Parse([]byte("1\n00:00:01,000 --> 00:00:02,000\nL'été déjà l\xc3 , œuvre"))

	require.NoError(t, err)
	assert.Equal(t, "L'été déjà lÃ , œuvre", cues[0].Text)
}

func Test_Parse_Rejects_Unknown_Encodings(t *testing.T) {
	_, err := Parse([]byte("1\n00:00:01,000 --> 00:00:02,000\nIl a \x9dt\x9d"))

	assert.EqualError(t, err, "failed to decode subtitles: unknown text encoding")
}

func Test_Parse_Rejects_Files_Without_Cues(t *testing.T) {
	for _, content := range []string{"", "not a subtitle file"} {
		_, err := Parse([]byte(content))
		assert.ErrorIs(t, err, ErrNoCue)
	}
}

func Test_Parse_Accepts_Unusual_Times(t *testing.T) {
	want := []Cue{{Start: 3 * time.Second, End: 4 * time.Second, Text: "Hello"}}
	for _, times := range []string{"00:00:03 --> 00:00:04", "00:00:03, 000 --> 00:00:04, 000", "0:0:3.0-->0:0:4.0", "00:00:02,1000 --> 00:00:03,1000"} {
		cues, err := Parse([]byte("1\n" + times + "\nHello\n"))

		require.NoError(t, err, times)
		assert.Equal(t, want, cues, times)
	}
}

func Test_Parse_Rejects_Invalid_Times(t *testing.T) {
	const first = "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n"
	for _, times := range []string{"00:03,000 --> 00:04,000", "-00:00:03,000 --> 00:00:04,000", "00:00:03,000 --> "} {
		_, err := Parse([]byte(first + "2\n" + times + "\nBye\n"))
		assert.ErrorContains(t, err, times)
	}

	cues, err := Parse([]byte(first + "Paris --> London\n"))
	require.NoError(t, err)
	assert.Equal(t, "Hello\n\nParis --> London", cues[0].Text)
}

func Test_Format_Writes_What_Was_Parsed(t *testing.T) {
	content := "1\n00:00:01,500 --> 00:00:03,000 X1:10\n<i>Hello</i>\nthere\n\n2\n10:59:59,999 --> 11:00:00,000\nBye\n\n"

	cues, err := Parse([]byte(content))

	require.NoError(t, err)
	assert.Equal(t, content, string(Format(cues)))
}

func Test_Retime_Drops_Cues_Before_The_Start(t *testing.T) {
	cues := []Cue{
		{Start: 1 * time.Second, End: 2 * time.Second, Text: "before"},
		{Start: 4 * time.Second, End: 6 * time.Second, Text: "partly before"},
		{Start: 8 * time.Second, End: 9 * time.Second, Text: "after"},
	}

	retimed := Retime(cues, func(t time.Duration) time.Duration { return t - 5*time.Second })

	assert.Equal(t, []Cue{
		{Start: 0, End: 1 * time.Second, Text: "partly before"},
		{Start: 3 * time.Second, End: 4 * time.Second, Text: "after"},
	}, retimed)
	assert.Equal(t, 1*time.Second, cues[0].Start, "the original cues must not change")
}

func Test_PlainText_Removes_Formatting(t *testing.T) {
	cue := Cue{Text: `{\an8}<font color="red">Hello</font> there`}

	assert.Equal(t, "  Hello  there", cue.PlainText())
}

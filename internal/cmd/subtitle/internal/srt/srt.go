// Package srt reads and writes SubRip files.
package srt

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// ErrNoCue is returned for files without subtitles.
var ErrNoCue = errors.New("no subtitle found")

// Cue is a text shown between two times.
type Cue struct {
	Start time.Duration
	End   time.Duration
	// Position is what follows the times on their line, e.g. " X1:100 X2:200".
	Position string
	Text     string
}

// PlainText returns the text of the cue without its formatting.
func (c Cue) PlainText() string {
	return markupRegexp.ReplaceAllString(c.Text, " ")
}

var (
	// Milliseconds may be missing, preceded by a space, or rounded up to 1000.
	timesRegexp = regexp.MustCompile(
		`^\s*(\d+):(\d+):(\d+)(?:[,.]\s*(\d{1,4}))?\s*-->\s*(\d+):(\d+):(\d+)(?:[,.]\s*(\d{1,4}))?(.*)$`)
	// Lines that look like times, unlike texts with an arrow.
	invalidTimesRegexp = regexp.MustCompile(`\d:\d.*-->|-->.*\d:\d`)

	markupRegexp = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)
	numberRegexp = regexp.MustCompile(`^\s*\d+\s*$`)
)

// Parse reads UTF-8 and UTF-16 files, and falls back to Windows-1252 as many older subtitles use it.
// It returns an error for other encodings that can be told apart, as text would be unreadable.
func Parse(data []byte) ([]Cue, error) {
	decoded, err := decode(data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode subtitles: %w", err)
	}

	var cues []Cue
	var text []string
	// The text of a cue may contain empty lines, so it only ends where the next cue starts.
	endCue := func() {
		if len(cues) > 0 {
			cues[len(cues)-1].Text = strings.Trim(strings.Join(text, "\n"), "\n")
		}
		text = nil
	}

	content := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(decoded)
	for line := range strings.SplitSeq(content, "\n") {
		matches := timesRegexp.FindStringSubmatch(line)
		if matches == nil {
			if invalidTimesRegexp.MatchString(line) {
				// As text, it would be shown with the previous cue.
				return nil, fmt.Errorf("invalid subtitle times: %q", line)
			}
			text = append(text, line)
			continue
		}

		if last := len(text) - 1; last >= 0 && numberRegexp.MatchString(text[last]) {
			text = text[:last]
		}
		endCue()
		cues = append(cues, Cue{
			Start:    parseTime(matches[1:5]),
			End:      parseTime(matches[5:9]),
			Position: strings.TrimRight(matches[9], " \t"),
		})
	}
	endCue()

	if len(cues) == 0 {
		return nil, ErrNoCue
	}
	return cues, nil
}

func decode(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) {
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data)
		return string(decoded), err
	}

	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if utf8.Valid(data) {
		return string(data), nil
	}

	// Text with accents is hardly ever valid UTF-8 by chance, so this is a UTF-8 file of which some characters are
	// damaged, unless most of them are invalid.
	var decoded strings.Builder
	valid, invalid, undefined := 0, 0, 0
	for rest := data; len(rest) > 0; {
		r, size := utf8.DecodeRune(rest)
		if r == utf8.RuneError && size == 1 {
			r = charmap.Windows1252.DecodeByte(rest[0])
			invalid++
			if r == utf8.RuneError {
				undefined++
			}
		} else if size > 1 {
			valid++
		}
		decoded.WriteRune(r)
		rest = rest[size:]
	}
	if valid > invalid {
		return decoded.String(), nil
	}
	if undefined > 0 {
		return "", errors.New("unknown text encoding")
	}
	text, err := charmap.Windows1252.NewDecoder().Bytes(data)
	return string(text), err
}

// parseTime takes hours, minutes, seconds and milliseconds, which may be empty.
func parseTime(parts []string) time.Duration {
	var values [4]time.Duration
	for i, part := range parts {
		value, _ := strconv.Atoi(part)
		values[i] = time.Duration(value)
	}
	return values[0]*time.Hour + values[1]*time.Minute + values[2]*time.Second + values[3]*time.Millisecond
}

// Retime converts the times of cues, dropping those that would end before the video starts.
func Retime(cues []Cue, convert func(time.Duration) time.Duration) []Cue {
	retimed := make([]Cue, 0, len(cues))
	for _, cue := range cues {
		cue.Start, cue.End = max(0, convert(cue.Start)), convert(cue.End)
		if cue.End > 0 {
			retimed = append(retimed, cue)
		}
	}
	return retimed
}

// Format returns the content of a SubRip file.
func Format(cues []Cue) []byte {
	var content []byte
	for i, cue := range cues {
		content = fmt.Appendf(content, "%d\n%s --> %s%s\n%s\n\n",
			i+1, formatTime(cue.Start), formatTime(cue.End), cue.Position, cue.Text)
	}
	return content
}

func formatTime(t time.Duration) string {
	ms := t.Round(time.Millisecond).Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

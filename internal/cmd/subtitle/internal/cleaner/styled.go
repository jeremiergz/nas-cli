package cleaner

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// styled is a text in which each byte is in italics or not. It allows patterns to match text whatever its formatting.
type styled struct {
	chars  string
	italic []bool
}

func (t *styled) append(s string, italic bool) {
	t.chars += s
	t.italic = append(t.italic, slices.Repeat([]bool{italic}, len(s))...)
}

func (t styled) slice(start, end int) styled {
	return styled{chars: t.chars[start:end], italic: t.italic[start:end]}
}

// replace returns the text with another one in place of what is between start and end.
// The new text is only in italics if both sides are, so that it never splits nor extends them.
func (t styled) replace(start, end int, s string) styled {
	italic := start > 0 && t.italic[start-1] && end < len(t.italic) && t.italic[end]

	var result styled
	result.chars = t.chars[:start] + s + t.chars[end:]
	result.italic = slices.Concat(t.italic[:start], slices.Repeat([]bool{italic}, len(s)), t.italic[end:])
	return result
}

// replaceMatch works as replace for the first match of a pattern, and reports whether there is one.
// If the pattern has a group, only this group is replaced.
func (t styled) replaceMatch(pattern *regexp.Regexp, s string) (styled, bool) {
	match := pattern.FindStringSubmatchIndex(t.chars)
	if match == nil {
		return t, false
	}
	start, end := match[0], match[1]
	if len(match) > 2 {
		start, end = match[2], match[3]
	}
	return t.replace(start, end, s), true
}

func (t styled) trim() styled {
	start := len(t.chars) - len(strings.TrimLeftFunc(t.chars, unicode.IsSpace))
	end := len(strings.TrimRightFunc(t.chars, unicode.IsSpace))
	return t.slice(start, max(start, end))
}

func (t styled) lines() []styled {
	var lines []styled
	start := 0
	for line := range strings.SplitSeq(t.chars, "\n") {
		lines = append(lines, t.slice(start, start+len(line)))
		start += len(line) + 1
	}
	return lines
}

// String returns the text with its italics as tags, which never start nor end with a space.
func (t styled) String() string {
	var b strings.Builder
	for start := 0; start < len(t.chars); {
		end := start + 1
		for end < len(t.chars) && t.italic[end] == t.italic[start] {
			end++
		}

		run := t.chars[start:end]
		if text := strings.TrimSpace(run); t.italic[start] && text != "" {
			before, after, _ := strings.Cut(run, text)
			run = before + "<i>" + text + "</i>" + after
		}
		b.WriteString(run)
		start = end
	}
	return b.String()
}

var (
	// Any other text between angle brackets is meant to be read.
	tagRegexp = regexp.MustCompile(
		`(?i)</?(i|b|u|s|em|strong|font|span|div|p|br|c|v|lang|ruby|rt|rp|big|small|center|tt)\b[^<>\n]*>` +
			// Some files have lost the backslash of {\an8}, or have it as the character that "\a" stands for.
			"|" + `\{[\\\x07][^{}\n]*\}|\{an[1-9]\}`)
	alignmentRegexp       = regexp.MustCompile(`(?:\\a|\x07|\{a)n([1-9])`)
	legacyAlignmentRegexp = regexp.MustCompile(`\\a(\d{1,2})`)
	italicRegexp          = regexp.MustCompile(`\\i([01])`)
	// "&amp;" is repeated in texts that were escaped several times.
	entityRegexp = regexp.MustCompile(`&(?:amp;)*(#\d+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)

	lineBreakReplacer = strings.NewReplacer(`\N`, "\n", `\h`, " ")
)

// parsedText is the text of a cue without markup.
type parsedText struct {
	styled
	// alignment is where to show the cue, as on a numeric keypad. It is 0 if not specified.
	alignment int
	// alignmentLine is the line that has the alignment.
	alignmentLine int
	// tags is the number of tags that will not be written again.
	tags int
}

func parseText(text string) parsedText {
	text = entityRegexp.ReplaceAllStringFunc(text, func(entity string) string {
		return html.UnescapeString("&" + entityRegexp.FindStringSubmatch(entity)[1] + ";")
	})
	// Directional marks are needed to show some languages correctly, but are left over from others.
	keepMarks := strings.ContainsFunc(text, isRightToLeft)

	var parsed parsedText
	italic := false
	appendText := func(s string) {
		parsed.append(normalizeCharacters(lineBreakReplacer.Replace(s), keepMarks), italic)
	}

	last := 0
	for _, match := range tagRegexp.FindAllStringSubmatchIndex(text, -1) {
		appendText(text[last:match[0]])
		last = match[1]

		tag := text[match[0]:match[1]]
		if match[2] < 0 {
			if value := italicRegexp.FindStringSubmatch(tag); value != nil {
				italic = value[1] == "1"
				continue
			}
			if alignment := parseAlignment(tag); alignment == 0 {
				parsed.tags++
			} else if parsed.alignment == 0 {
				parsed.alignment = alignment
				parsed.alignmentLine = strings.Count(parsed.chars, "\n")
			}
			continue
		}

		closing := tag[1] == '/'
		switch strings.ToLower(text[match[2]:match[3]]) {
		case "i":
			italic = !closing
		case "br":
			appendText("\n")
			parsed.tags++
		default:
			if !closing {
				parsed.tags++
			}
		}
	}
	appendText(text[last:])

	return parsed
}

// parseAlignment returns 0 if the tag does not set the alignment.
func parseAlignment(tag string) int {
	if match := alignmentRegexp.FindStringSubmatch(tag); match != nil {
		alignment, _ := strconv.Atoi(match[1])
		return alignment
	}
	if match := legacyAlignmentRegexp.FindStringSubmatch(tag); match != nil {
		switch alignment, _ := strconv.Atoi(match[1]); alignment {
		case 1, 2, 3:
			return alignment
		case 5, 6, 7:
			return alignment + 2
		case 9, 10, 11:
			return alignment - 5
		}
	}
	return 0
}

func isRightToLeft(r rune) bool {
	return unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana, unicode.Nko)
}

// normalizeCharacters removes what cannot be seen, and replaces unusual spaces.
func normalizeCharacters(s string, keepDirectionalMarks bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t', r == '\u00a0':
			return ' '
		case unicode.IsControl(r), r == '\u00ad', r == '\u200b', r == '\u2060', r == '\ufeff':
			return -1
		case r == '\u200e', r == '\u200f', '\u202a' <= r && r <= '\u202e', '\u2066' <= r && r <= '\u2069':
			if !keepDirectionalMarks {
				return -1
			}
		}
		return r
	}, s)
}

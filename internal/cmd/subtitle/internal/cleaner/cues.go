package cleaner

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/srt"
)

// What was removed is replaced by a mark until the text around it is joined, for it to be told apart from the original
// punctuation and spaces. It cannot be in the original text, which has no control characters.
const (
	mark     = "\x00"
	markRune = '\x00'
)

// Classes of characters in patterns.
const (
	blank = `[\s\x00\p{Zs}]*`
	dash  = `[-–—‐‑]`
	note  = `[♪♫♬♩]`
)

// cue is a subtitle being cleaned.
type cue struct {
	srt.Cue
	parsedText
	original string
	// speakers is the number of lines that started with a dash.
	speakers int
}

func cleanCues(originals []srt.Cue) ([]srt.Cue, Report) {
	report := Report{Cues: len(originals)}
	cues := parseCues(originals, &report)
	removeDescriptions(cues, &report)

	var cleaned []srt.Cue
	for _, c := range cues {
		text := c.clean(&report)
		if text == "" {
			continue
		}
		if text != c.original {
			report.Edited++
		}
		cleaned = append(cleaned, srt.Cue{Start: c.Start, End: c.End, Text: text})
	}
	report.Kept = len(cleaned)
	return cleaned, report
}

// parseCues merges consecutive cues that are shown at the same time.
func parseCues(originals []srt.Cue, report *Report) []*cue {
	var cues []*cue
	for _, original := range originals {
		parsed := parseText(original.Text)
		report.Tags += parsed.tags

		if len(cues) > 0 {
			last := cues[len(cues)-1]
			if last.Start == original.Start && last.End == original.End {
				last.append("\n", false)
				last.chars += parsed.chars
				last.italic = append(last.italic, parsed.italic...)
				last.original += "\n" + original.Text
				report.Merged++
				continue
			}
		}
		cues = append(cues, &cue{Cue: original, parsedText: parsed, original: original.Text})
	}

	for _, c := range cues {
		c.speakers = countSpeakers(c.lines())
	}
	return cues
}

// Matches the dash before what someone says, but not the ones of an interruption.
var speakerDashRegexp = regexp.MustCompile(`^` + blank + dash + `(?:[^-–—‐‑]|$)`)

func countSpeakers(lines []styled) int {
	count := 0
	for _, line := range lines {
		if speakerDashRegexp.MatchString(line.chars) {
			count++
		}
	}
	return count
}

// clean returns the text to show, which is empty if there is nothing left. Descriptions must already be removed.
func (c *cue) clean(report *Report) string {
	lines := c.lines()
	report.Speakers += removeSpeakers(lines)
	report.Lyrics += removeLyrics(lines)

	var kept []styled
	// Whether the dash of the current speaker was alone on its line, e.g. after removing their name.
	isDashMissing := false
	for i, line := range lines {
		isSpeaker := speakerDashRegexp.MatchString(line.chars)
		line = tidyLine(line)
		if line.chars == "" {
			isDashMissing = isDashMissing || isSpeaker
			if isSpeaker && i == c.alignmentLine {
				c.alignment = 0
			}
			continue
		}
		if isDashMissing && !isSpeaker && c.speakers > 1 {
			line = line.replace(0, 0, "- ")
		}
		isDashMissing = false
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		return ""
	}

	// Dashes tell speakers apart, so they are useless once there is only one.
	if c.speakers > 1 && countSpeakers(kept) == 1 && speakerDashRegexp.MatchString(kept[0].chars) {
		kept[0], _ = kept[0].replaceMatch(leadingDashRegexp, "")
	}

	texts := make([]string, len(kept))
	for i, line := range kept {
		texts[i] = line.String()
	}
	text := strings.Join(texts, "\n")
	if c.alignment != 0 {
		text = fmt.Sprintf(`{\an%d}%s`, c.alignment, text)
	}
	return text
}

var (
	leadingDashRegexp = regexp.MustCompile(`^` + dash + `\s*`)
	// Matches the dashes of "-[sighs]-Hello" or "- -Hello", but not of "--Hello" that was interrupted.
	repeatedDashRegexp = regexp.MustCompile(`^` + dash + `([\s\x00]` + blank + dash + `\s*)[^-–—‐‑]`)
	// Matches a comma, a colon or a period that came after what was removed, but not an ellipsis.
	leadingPunctuationRegexp = regexp.MustCompile(
		`^(?:` + dash + `\s*)?(` + blank + mark + blank + `(?:[,;]+\s*|:+(?:\s+|$)|\.(?:\s+|$)))`)
	// Matches the colon of a speaker name, which previous versions of this command did not remove with "[John]: Hello".
	leadingColonRegexp  = regexp.MustCompile(`^(?:` + dash + `\s*)?(:(?:\s+|$))`)
	emptyQuotesRegexp   = regexp.MustCompile(`(?:^|[\s\x00-])(["“«'‘]` + blank + mark + blank + `["”»'’])(?:$|[\s\x00.,!?])`)
	removedRegexp       = regexp.MustCompile(blank + mark + blank)
	multipleSpaceRegexp = regexp.MustCompile(`  +`)
	// Matches a speaker's dash that is not followed by exactly one space.
	dashSpacingRegexp = regexp.MustCompile(`^` + dash + `(\s*)[^-–—‐‑\s]`)
	onlyDashesRegexp  = regexp.MustCompile(`^[-–—‐‑\s]*$`)
)

// tidyLine joins the text around what was removed. It returns an empty text if there is nothing left to read.
func tidyLine(line styled) styled {
	line = line.trim()
	isAltered := strings.Contains(line.chars, mark)

	line, _ = line.replaceMatch(repeatedDashRegexp, " ")
	if isAltered {
		for found := true; found; {
			line, found = line.replaceMatch(emptyQuotesRegexp, mark)
		}
		line, _ = line.replaceMatch(leadingPunctuationRegexp, mark)
		for {
			match := removedRegexp.FindStringIndex(line.chars)
			if match == nil {
				break
			}
			line = joinAround(line, match[0], match[1])
		}
	}
	line, _ = line.trim().replaceMatch(leadingColonRegexp, "")
	for found := true; found; {
		line, found = line.replaceMatch(multipleSpaceRegexp, " ")
	}
	line = line.trim()

	hasText := strings.ContainsFunc(line.chars, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) })
	if onlyDashesRegexp.MatchString(line.chars) || isAltered && !hasText {
		return styled{}
	}

	line, _ = line.replaceMatch(dashSpacingRegexp, " ")
	return line
}

// joinAround replaces what was removed between start and end by a space, or by nothing where there should not be one.
func joinAround(line styled, start, end int) styled {
	left, _ := utf8.DecodeLastRuneInString(line.chars[:start])
	right, size := utf8.DecodeRuneInString(line.chars[end:])
	next, _ := utf8.DecodeRuneInString(line.chars[end+size:])
	if start == 0 || end == len(line.chars) {
		return line.replace(start, end, "")
	}

	removed := line.chars[start:end]
	hadSpaceBefore := !strings.HasPrefix(removed, mark)
	hadSpaceAfter := !strings.HasSuffix(removed, mark)

	switch {
	case right == ',' || right == '.' && next != '.':
		if strings.ContainsRune(",;:.!?…", left) {
			// The sentence already has its punctuation.
			end += size
		}
		return line.replace(start, end, "")
	case strings.ContainsRune(".;:!?…", right) && !hadSpaceAfter:
		return line.replace(start, end, "")
	case strings.ContainsRune(`"'“‘«¿¡`, left) && !hadSpaceBefore && isOutside(line.chars[:start-utf8.RuneLen(left)], false):
		return line.replace(start, end, "")
	case strings.ContainsRune(`"'”’»`, right) && !hadSpaceAfter && isOutside(line.chars[end+size:], true):
		return line.replace(start, end, "")
	default:
		return line.replace(start, end, " ")
	}
}

// isOutside reports whether the text before or after a quotation mark is separated from it.
func isOutside(text string, after bool) bool {
	r, _ := utf8.DecodeLastRuneInString(text)
	if after {
		r, _ = utf8.DecodeRuneInString(text)
	}
	return text == "" || !unicode.IsLetter(r) && !unicode.IsNumber(r)
}

var closingBrackets = map[rune]rune{'(': ')', '[': ']', '{': '}', '（': '）', '［': '］', '【': '】'}

// bracket is a text between brackets. If they are not closed, end is negative.
type bracket struct {
	start   int
	end     int
	closing rune
}

// nextBracket returns the first text between brackets from the given position, and false if there is none.
// Brackets of the same type may be nested.
func nextBracket(text string, from int, closedOnly bool) (bracket, bool) {
	for i, r := range text[from:] {
		closing, ok := closingBrackets[r]
		start := from + i
		content := text[start+utf8.RuneLen(r):]
		if !ok || r == '{' && !startsInLowercase(content) || isSmiley(text[:start], content) {
			continue
		}

		depth := 1
		for j, c := range content {
			switch c {
			case r:
				depth++
			case closing:
				depth--
			}
			if depth == 0 {
				end := start + utf8.RuneLen(r) + j + utf8.RuneLen(c)
				return bracket{start: start, end: end, closing: closing}, true
			}
		}
		if !closedOnly {
			return bracket{start: start, end: -1, closing: closing}, true
		}
	}
	return bracket{}, false
}

// startsInLowercase tells descriptions from texts shown on screen, for which some files use curly brackets.
func startsInLowercase(text string) bool {
	r, _ := utf8.DecodeRuneInString(strings.TrimLeft(text, " "))
	return unicode.IsLower(r)
}

// isSmiley reports whether an opening bracket is the mouth of ":(".
func isSmiley(before, content string) bool {
	if !strings.HasSuffix(before, ":") && !strings.HasSuffix(before, ";") && !strings.HasSuffix(before, ":-") {
		return false
	}
	line, _, _ := strings.Cut(content, "\n")
	return !strings.Contains(line, ")")
}

// removeDescriptions removes sound descriptions, which are texts between brackets.
func removeDescriptions(cues []*cue, report *Report) {
	for _, c := range cues {
		for from := 0; ; {
			b, ok := nextBracket(c.chars, from, true)
			if !ok {
				break
			}
			c.removeDescription(b.start, b.end)
			from = b.start
			report.Descriptions++
		}
	}

	for i, c := range cues {
		b, ok := nextBracket(c.chars, 0, false)
		if !ok {
			continue
		}

		// Long descriptions may end in the next cue.
		if i+1 < len(cues) {
			next := cues[i+1]
			end := strings.IndexRune(next.chars, b.closing)
			other, hasOther := nextBracket(next.chars, 0, false)
			if end >= 0 && (!hasOther || end < other.start) {
				c.removeDescription(b.start, len(c.chars))
				next.removeDescription(0, end+utf8.RuneLen(b.closing))
				report.Descriptions++
				continue
			}
		}

		// Otherwise the closing bracket is missing. What looks like a sentence is kept, as a bracket may also be a
		// letter that was not recognized.
		lineStart := strings.LastIndex(c.chars[:b.start], "\n") + 1
		lineEnd := len(c.chars)
		if length := strings.Index(c.chars[b.start:], "\n"); length >= 0 {
			lineEnd = b.start + length
		}
		line := strings.TrimSpace(c.chars[b.start:lineEnd])
		if onlyDashesRegexp.MatchString(strings.ReplaceAll(c.chars[lineStart:b.start], mark, "")) &&
			!strings.ContainsAny(line[len(line)-1:], ".!?") && !strings.HasSuffix(line, "…") {
			c.removeDescription(b.start, lineEnd)
			report.Descriptions++
		}
	}
}

// removeDescription leaves a mark on each line, whose number does not change.
func (c *cue) removeDescription(start, end int) {
	lines := strings.Count(c.chars[start:end], "\n")
	c.styled = c.replace(start, end, mark+strings.Repeat("\n"+mark, lines))
}

var (
	// Matches "JOHN:", "MAN 1:", "DR. SMITH:", "O'BRIEN:" or "McCOY:". Accents may be separate characters.
	speakerRegexp = regexp.MustCompile(
		`^` + blank + `(?:` + dash + blank + `)?` +
			`((?:\p{Lu}\p{Ll}{1,2})?\p{Lu}[\p{Lu}\p{Mn}0-9 .'’#&/-]*)(` + blank + `):(\s*)`)
	// Matches "John:" or "[John]:" where a description was removed right before the colon.
	describedSpeakerRegexp = regexp.MustCompile(
		`^` + blank + `(?:` + dash + blank + `)?` +
			`((?:\p{Lu}[\p{L}\p{Mn}0-9.'’-]*\s*){0,3}` + mark + blank + `:(?:\s+|$|` + mark + `))`)
	// Matches the marks that some live captions have when someone else speaks.
	speakerChangeRegexp = regexp.MustCompile(`^` + blank + `(>>+\s+)`)

	simpleNameRegexp = regexp.MustCompile(`^[\p{Lu}\p{Mn}0-9 ]+$`)
)

// Words in capitals before a colon that do not tell who speaks.
var notSpeakers = []string{
	"ATTENTION", "CAUTION", "DANGER", "DATE", "FYI", "IMPORTANT", "NB", "N.B.", "NOTE", "NOTICE", "PS", "P.S.", "SPOILER",
	"SPOILERS", "TIME", "URGENT", "WARNING",
}

// removeSpeakers removes names before what people say, and returns how many there were.
func removeSpeakers(lines []styled) int {
	replaceSpeakerChanges(lines)

	count := 0
	for i, line := range lines {
		if start, end := speakerName(lines, i); end > 0 {
			lines[i] = line.replace(start, end, mark)
			count++
		} else if cleaned, ok := line.replaceMatch(describedSpeakerRegexp, mark); ok {
			lines[i] = cleaned
			count++
		}
	}
	return count
}

// replaceSpeakerChanges uses dashes to tell speakers apart, if there are several.
func replaceSpeakerChanges(lines []styled) {
	changes := 0
	for _, line := range lines {
		if speakerChangeRegexp.MatchString(line.chars) {
			changes++
		}
	}
	replacement := ""
	if changes > 1 {
		replacement = "- "
	}
	for i, line := range lines {
		lines[i], _ = line.replaceMatch(speakerChangeRegexp, replacement)
	}
}

// speakerName returns where the name at the start of a line is, with its colon. If there is none, end is 0.
func speakerName(lines []styled, index int) (start, end int) {
	line := lines[index].chars
	match := speakerRegexp.FindStringSubmatchIndex(line)
	if match == nil {
		return 0, 0
	}
	name, separator := line[match[2]:match[3]], line[match[4]:match[5]]
	rest := line[match[1]:]

	// This is a time such as "AT 10:30", an address or a smiley.
	if next, _ := utf8.DecodeRuneInString(rest); match[6] == match[7] && (unicode.IsNumber(next) || strings.ContainsRune("/()", next)) {
		return 0, 0
	}
	if slices.Contains(notSpeakers, strings.TrimSpace(name)) {
		return 0, 0
	}

	// Texts shown on screen often look like names with punctuation, or with a space before the colon as in French.
	// They are followed by more capitals or by a number, unlike names.
	hasSpace := strings.HasSuffix(name, " ") && !strings.Contains(separator, mark)
	if hasSpace || !simpleNameRegexp.MatchString(name) {
		said := strings.Trim(rest, " "+mark)
		if said == "" && index+1 < len(lines) {
			said = strings.Trim(lines[index+1].chars, " "+mark)
		}
		if !strings.ContainsFunc(said, unicode.IsLower) && (said != "" || hasSpace) {
			return 0, 0
		}
	}
	return match[2], match[1]
}

var (
	lyricsStartRegexp = regexp.MustCompile(`^` + blank + `(?:` + dash + blank + `)?["“«']?` + note)
	lyricsEndRegexp   = regexp.MustCompile(note + `["”»']?[\s\x00.,!?]*$`)
	onlyNotesRegexp   = regexp.MustCompile(`^` + blank + `(?:` + dash + blank + `)?(?:` + note + blank + `)+$`)
	notesRegexp       = regexp.MustCompile(note + `(?:\s*` + note + `)*`)
	// Matches lyrics next to something else on the same line.
	inlineLyricsRegexp = regexp.MustCompile(note + `(?:\s*` + note + `)*[^♪♫♬♩]*` + note + `(?:\s*` + note + `)*`)

	// Some files use these instead of notes.
	hashStartRegexp = regexp.MustCompile(`^` + blank + `(?:` + dash + blank + `)?(#)\s+[\p{L}'’"“(]`)
	hashEndRegexp   = regexp.MustCompile(`[^#\d](#)\s*$`)
	starStartRegexp = regexp.MustCompile(`^` + blank + `(?:` + dash + blank + `)?(\*+)\s`)
	starEndRegexp   = regexp.MustCompile(`[^*](\*+)\s*$`)
)

// removeLyrics removes lines marked as music, and returns how many there were.
func removeLyrics(lines []styled) int {
	count := 0
	for start := 0; start < len(lines); {
		end := start + 1
		for end < len(lines) && !speakerDashRegexp.MatchString(lines[end].chars) {
			end++
		}
		count += removeSpeakerLyrics(lines[start:end])
		start = end
	}
	return count
}

// removeSpeakerLyrics works as removeLyrics for lines that come from the same person.
func removeSpeakerLyrics(lines []styled) int {
	useNotes(lines)

	count := 0
	isSinging := false
	for i, line := range lines {
		starts, ends := lyricsStartRegexp.MatchString(line.chars), lyricsEndRegexp.MatchString(line.chars)
		if (!starts || !ends) && len(notesRegexp.FindAllString(line.chars, -1))%2 == 0 {
			for found := true; found; {
				if line, found = line.replaceMatch(inlineLyricsRegexp, mark); found {
					count++
				}
			}
			lines[i] = line
			starts, ends = false, false
		}

		isLyrics := starts || ends || isSinging
		switch {
		case onlyNotesRegexp.MatchString(line.chars):
			// Notes may only mean that there is music, unless there are others further.
			isSinging = !isSinging &&
				slices.ContainsFunc(lines[i+1:], func(l styled) bool { return lyricsEndRegexp.MatchString(l.chars) })
		case ends:
			isSinging = false
		case starts:
			isSinging = true
		}

		if isLyrics {
			if strings.Trim(line.chars, " "+mark) != "" {
				count++
			}
			lines[i] = line.replace(dashEnd(line.chars), len(line.chars), mark)
		}
	}
	return count
}

// dashEnd returns where the text starts after the dash of a speaker.
func dashEnd(line string) int {
	if !speakerDashRegexp.MatchString(line) {
		return 0
	}
	return len(line) - len(strings.TrimLeft(line, " -–—‐‑"+mark))
}

// useNotes replaces other characters that mark lyrics with notes.
func useNotes(lines []styled) {
	isBlank := func(l styled) bool { return strings.Trim(l.chars, " "+mark) == "" }
	for len(lines) > 0 && isBlank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && isBlank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return
	}

	// These characters have other uses, so lyrics must start with them. Lyrics between stars must also end with them.
	if slices.ContainsFunc(lines, func(l styled) bool { return hashStartRegexp.MatchString(l.chars) }) {
		for i := range lines {
			lines[i], _ = lines[i].replaceMatch(hashStartRegexp, "♪")
			lines[i], _ = lines[i].replaceMatch(hashEndRegexp, "♪")
		}
	}
	if starStartRegexp.MatchString(lines[0].chars) && starEndRegexp.MatchString(lines[len(lines)-1].chars) {
		for i := range lines {
			lines[i], _ = lines[i].replaceMatch(starStartRegexp, "♪ ")
			lines[i], _ = lines[i].replaceMatch(starEndRegexp, "♪")
		}
	}
}

package cleaner

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/srt"
)

func srtTime(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

// newCues returns cues that are shown one after the other.
func newCues(texts ...string) []srt.Cue {
	cues := make([]srt.Cue, len(texts))
	for i, text := range texts {
		cues[i] = srt.Cue{Start: srtTime(2 * i), End: srtTime(2*i + 1), Text: text}
	}
	return cues
}

func texts(cues []srt.Cue) []string {
	var texts []string
	for _, cue := range cues {
		texts = append(texts, cue.Text)
	}
	return texts
}

// textTest gives what must be left of a cue, which is empty if it must be removed.
type textTest struct {
	text string
	want string
}

func runTextTests(t *testing.T, tests []textTest) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			cues, _ := cleanCues(newCues(tt.text))
			assert.Equal(t, tt.want, strings.Join(texts(cues), "|"))

			again, report := cleanCues(cues)
			assert.Equal(t, cues, again, "cleaning again must not change anything")
			assert.False(t, report.Changed())
		})
	}
}

func Test_Descriptions(t *testing.T) {
	runTextTests(t, []textTest{
		{"[dramatic music]", ""},
		{"( wood crackling )", ""},
		{"[gunshot] Run!", "Run!"},
		{"(explosion) [debris falling] Run!", "Run!"},
		{"Run! [gunshot]", "Run!"},
		{"I was [sighs] tired", "I was tired"},
		{"Hello.(sighs)I know", "Hello. I know"},
		{"Three cat(s) left", "Three cat left"},
		{"(thunder\nrattling)", ""},
		{"(thunder\nrattling) Run!", "Run!"},
		{"Stay here. (thunder\nrattling) Run!", "Stay here.\nRun!"},
		{"<i>[music</i>\n<i>playing]</i>\nHi", "Hi"},
		{"[<i>music</i> playing] Hi", "Hi"},
		// Nested, and of other kinds.
		{"((nested) inner) Hi", "Hi"},
		{"[outer [inner] rest] Hi", "Hi"},
		{"[a (b) c] Hi", "Hi"},
		{"（ため息）Hi", "Hi"},
		{"【音楽】Hi", "Hi"},
		{"［音楽］Hi", "Hi"},
		{"{sighs} Hi", "Hi"},
		// These are not descriptions.
		{"{ÉPISODE 5}", "{ÉPISODE 5}"},
		{"a) first\nb) second", "a) first\nb) second"},
		{"J'essaierai :)", "J'essaierai :)"},
		{"Smile :( okay\nsecond line", "Smile :( okay\nsecond line"},
	})
}

func Test_Descriptions_Without_Closing_Bracket(t *testing.T) {
	runTextTests(t, []textTest{
		{"[groans", ""},
		{"- [groans\n- Hey!", "Hey!"},
		{"[groans\nHey!", "Hey!"},
		{"[indistinct chatter[", ""},
		// Dialogue must not be lost because of a typo.
		{"You know [ love you", "You know [ love you"},
		{"when [I was a little girl", "when [I was a little girl"},
		{"Look (at this\nI never closed it\nSee?", "Look (at this\nI never closed it\nSee?"},
		{"Je sais,\n[Tu pourrais au moins me le dire !", "Je sais,\n[Tu pourrais au moins me le dire !"},
	})
}

func Test_Descriptions_Over_Two_Cues(t *testing.T) {
	cues, report := cleanCues(newCues("Come. [ Dog barking", "in the distance ]\nHere!", "[ Waves", "crashing ]", "Bye [x]"))

	assert.Equal(t, []string{"Come.", "Here!", "Bye"}, texts(cues))
	assert.Equal(t, 3, report.Descriptions)

	// The next cue has its own description.
	cues, _ = cleanCues(newCues("You [ love", "[sighs] Yes"))
	assert.Equal(t, []string{"You [ love", "Yes"}, texts(cues))
}

func Test_Punctuation_Around_Descriptions(t *testing.T) {
	runTextTests(t, []textTest{
		{"Wait [sighs], what?", "Wait, what?"},
		{"Wait, [sighs], what?", "Wait, what?"},
		{"Hello (sighs).", "Hello."},
		{"Hello! (sighs).", "Hello!"},
		{"Hello [sighs]?", "Hello?"},
		{"Quoi [soupir] ?", "Quoi ?"},
		{"Well [sighs]... no", "Well... no"},
		{"Well [sighs] ... no", "Well ... no"},
		{"[sighs], Hello", "Hello"},
		{"[sighs]. Hello", "Hello"},
		{"- [sighs], Hello", "- Hello"},
		{"[sighs]... Hello", "... Hello"},
		{"[sighs]!", ""},
		{"[sighs] ...", ""},
		{`"[sighs]"`, ""},
		{`"[sighs] Hello"`, `"Hello"`},
		{`"Hello [sighs]"`, `"Hello"`},
		{"« [soupir] Bonjour »", "« Bonjour »"},
		{`"Yes" [sighs] "No"`, `"Yes" "No"`},
		// Nothing was removed from these.
		{"...", "..."},
		{"?!", "?!"},
		{"Hello , you .", "Hello , you ."},
	})
}

func Test_Speakers(t *testing.T) {
	runTextTests(t, []textTest{
		{"NARRATOR: Once upon a time", "Once upon a time"},
		{"MAN 1: Hello", "Hello"},
		{"JOHN:Hello", "Hello"},
		{"JOHN:", ""},
		{"WALT JR.:\nYes.", "Yes."},
		{"DR. STAPLE: Hi", "Hi"},
		{"O'BRIEN: Hi", "Hi"},
		{"O’BRIEN: Hi", "Hi"},
		{"MARY-ANN: Hi", "Hi"},
		{"JOHN & MARY: Hi", "Hi"},
		{"MAN #2: Hi", "Hi"},
		{"McCOY: Hi", "Hi"},
		{"DiPIERRO: Hi", "Hi"},
		{"ÉLODIE: Bonjour.", "Bonjour."},
		{"E\u0301LODIE: Bonjour.", "Bonjour."},
		{"ÉLODIE : Bonjour.", "Bonjour."},
		{"<i>JOHN:</i> Hi", "Hi"},
		{"<i>JOHN: Hi</i>", "<i>Hi</i>"},
		{"Yes.\nJOHN: No.", "Yes.\nNo."},
		{"- JOHN: Hi.\n- MARY: Hello.", "- Hi.\n- Hello."},
		{"-JOHN: Hi.\n-Hello.", "- Hi.\n- Hello."},
		{"- Hi.\n- MALE CABINET MEMBER:\nIs it true?", "- Hi.\n- Is it true?"},
		// With a description.
		{"[on phone] JOHN: Hi", "Hi"},
		{"JOHN [on phone]: Hi", "Hi"},
		{"John [on phone]: Hi", "Hi"},
		{"[John]: Hi", "Hi"},
		{"- (Femme): Maman !", "- Maman !"},
		{"JOHN: [sighs] Hi", "Hi"},
		// Speaker changes of live captions.
		{"&gt;&gt; Hello", "Hello"},
		{">> JOHN: Hello", "Hello"},
		{">> Hello\n>> JOHN: Hi", "- Hello\n- Hi"},
		// Left over by previous versions.
		{": Hi", "Hi"},
		{":\nHi", "Hi"},
	})
}

func Test_Texts_That_Are_Not_Speakers(t *testing.T) {
	for _, text := range []string{
		"Narrator: Once upon a time",
		"narrator: Once upon a time",
		"Écoute: viens.",
		"Option A:\nBrandon takes the deal.",
		"Listen: no.",
		"WARNING: do not enter",
		"PS: I love you",
		"TIME: 10:30",
		"10:30 already",
		"AT 10:30, we leave",
		"HTTP://EXAMPLE.COM",
		"NOUVEAU TOTAL : 500",
		"SPOILER : IL MEURT",
		"NOM DE LA VICTIME : STOKES",
		"LOBOTOMY'S BLEAK HISTORY:\nPERFORMED ON 1,700 FINNS.",
	} {
		cues, report := cleanCues(newCues(text))
		assert.Equal(t, []string{text}, texts(cues))
		assert.Zero(t, report.Speakers, text)
	}
}

func Test_Dashes(t *testing.T) {
	runTextTests(t, []textTest{
		// Dashes may be outside of italics.
		{"- Combo.\n- <i>Salut, ça va ?</i>", "- Combo.\n- <i>Salut, ça va ?</i>"},
		{"- <i>Who?</i>\n- <i>Dawn!</i>", "- <i>Who?</i>\n- <i>Dawn!</i>"},
		{"-<i>Who?</i>", "- <i>Who?</i>"},
		{"<i>-Who?</i>", "<i>- Who?</i>"},
		{"-Hey\n-No", "- Hey\n- No"},
		{"-   Hey", "- Hey"},
		{"–Hey\n‐No", "– Hey\n‐ No"},
		{"-", ""},
		{"–\n‐", ""},
		// A dash is useless when nobody else speaks anymore.
		{"- [sighs]\n- Hello.", "Hello."},
		{"- Hello.\n- [door slams]", "Hello."},
		{"- Hello,\nyou.\n- [door slams]", "Hello,\nyou."},
		{"– (coughs)\n– Hello.", "Hello."},
		{"‐ [sighs]\n‐ Hello.", "Hello."},
		{"- <i>[sighs]</i>\n- <i>Hi</i>", "<i>Hi</i>"},
		{"- A.\n- [sighs]\n- B.", "- A.\n- B."},
		{"- Hello.", "- Hello."},
		{"- [sighs] Hello.", "- Hello."},
		{"Hello.\n- [sighs]\n- Hi.", "Hello.\n- Hi."},
		// Several of them.
		{"-[sighs]-Hello", "- Hello"},
		{"- -Hello", "- Hello"},
		{"- ‐Hello.\n- ‐", "Hello."},
		{"[laughs] -Hey", "- Hey"},
		{"--Hey", "--Hey"},
		{"I-- [gasps] --no", "I-- --no"},
	})
}

func Test_Lyrics(t *testing.T) {
	runTextTests(t, []textTest{
		{"♪ La la la ♪", ""},
		{"♫♫", ""},
		{"♬ tune ♬", ""},
		{"♪ Only at start", ""},
		{"Only at end ♫", ""},
		{"♪ <i>la la</i> ♪", ""},
		{"<i>♪</i> la la <i>♪</i>", ""},
		{`"♪ La la ♪"`, ""},
		{"JOHN: ♪ La la ♪", ""},
		{"♪ line one\nline two\nline three ♪", ""},
		{"♪\nWon't stop till I made it\nor they put me in the ground\n♪", ""},
		{"♪ one\n♪ two", ""},
		{"♪ Soul surrendering\nyour soul", ""},
		{"♪ Song lyric ♪\nNormal dialogue", "Normal dialogue"},
		{"Normal dialogue\n♪ Song lyric ♪", "Normal dialogue"},
		{"♪♪\nHey there!", "Hey there!"},
		{"- ♪ tense music plays\n- Hello.", "Hello."},
		{"- ♪ La la\nla la\n- Hello.", "Hello."},
		{"- ♪ La la ♪\n- ♪ La ♪", ""},
		// Next to dialogue.
		{"Wait, wait. ♪ Your one and only boyfriend ♪", "Wait, wait."},
		{"♪ Two bits ♪ thank you.", "thank you."},
		{"♪ [singing] la ♪ Hey!", "Hey!"},
		{"He said ♪ but moved on", "He said ♪ but moved on"},
		// With other characters.
		{"# I love you #", ""},
		{"<i># Moonlit,\nthe lunar eclipse #</i>", ""},
		{"# Been driving", ""},
		{"* where you lead,\nI will follow *", ""},
		{"* I will follow **", ""},
		{"[ loudly ]\n* I've got a premonition *", ""},
		{"#SEXE", "#SEXE"},
		{"# 1 in the world", "# 1 in the world"},
		{"Press #", "Press #"},
		{"*Bravi!", "*Bravi!"},
		{"* A footnote", "* A footnote"},
	})
}

func Test_Formatting(t *testing.T) {
	runTextTests(t, []textTest{
		{`<font color="#ffff00">Yellow</font> <b>bold</b> <u>underlined</u> <s>no</s>`, "Yellow bold underlined no"},
		{`<font size="20"><b>Big bold text</b></font>`, "Big bold text"},
		{`<span class="highlight">Span</span>`, "Span"},
		{"<font> </font>", ""},
		{"<B>[sighs]</B>", ""},
		{"<i>Hello</i>", "<i>Hello</i>"},
		{"<I>Hello</I>", "<i>Hello</i>"},
		{`<font color="red"><i>Hello</i></font>`, "<i>Hello</i>"},
		{"There's <i>absolutely</i> no way", "There's <i>absolutely</i> no way"},
		{"que<i> Time </i>passe", "que <i>Time</i> passe"},
		{"<i>Hello\nyou</i>", "<i>Hello</i>\n<i>you</i>"},
		{"<i>Hello", "<i>Hello</i>"},
		{"<i></i>", ""},
		{"<i>Hello [sighs] you</i>", "<i>Hello you</i>"},
		{"Hello<br>you<br/>all", "Hello\nyou\nall"},
		{`Hello\Nyou\hall`, "Hello\nyou all"},
		{"Hello  \n  you", "Hello\nyou"},
		// Blank lines would end the cue.
		{"Hello\n\nyou", "Hello\nyou"},
		{"\n \nHello\n<i> </i>\n", "Hello"},
		// These are not tags.
		{"< Let him through. >", "< Let him through. >"},
		{"<«incinérer>»", "<«incinérer>»"},
		{"1 < 2 > 0", "1 < 2 > 0"},
		{"I <3 you", "I <3 you"},
	})
}

func Test_Alignment(t *testing.T) {
	runTextTests(t, []textTest{
		{`{\an8}Hello`, `{\an8}Hello`},
		{`<i>{\an8}Hello</i>`, `{\an8}<i>Hello</i>`},
		{`{\an8}`, ""},
		{`{\an8}[sighs]`, ""},
		{`{\an8}[sighs]` + "\nHello", `{\an8}Hello`},
		{`{\an8}Hello {\an2}you`, `{\an8}Hello you`},
		{`{\a6}Hello`, `{\an8}Hello`},
		{`{\a2}Hello`, `{\an2}Hello`},
		{`{\a10}Hello`, `{\an5}Hello`},
		{`{\a4}Hello`, "Hello"},
		// The line that had the alignment is gone.
		{`-{\an8}` + "\n- Let's go.", "Let's go."},
		{`{\an8}- [sighs]` + "\n- Hello", "Hello"},
		{`{\an8}- Hello` + "\n- [sighs]", `{\an8}Hello`},
		// Damaged by other programs.
		{"{\x07n8}Hello", `{\an8}Hello`},
		{"{an8}Hello", `{\an8}Hello`},
		// Other tags.
		{`{\fs20\b1}Hello`, "Hello"},
		{`{\i1}Hello{\i0} you`, "<i>Hello</i> you"},
	})
}

func Test_Characters(t *testing.T) {
	runTextTests(t, []textTest{
		{"Tom & Jerry, AT&T", "Tom & Jerry, AT&T"},
		{"Tom &amp; Jerry", "Tom & Jerry"},
		{"Tom &amp;amp; Jerry", "Tom & Jerry"},
		{"I &lt;3 you", "I <3 you"},
		{"VOUS -&amp;gt; AMBASSADE", "VOUS -> AMBASSADE"},
		{"It&#39;s &#x27;me&apos;", "It's 'me'"},
		{"&quot;Acme&reg;&nbsp;&copy;&quot;", `"Acme® ©"`},
		{"R&B; &unknown;", "R&B; &unknown;"},
		{"Hello\u00a0you\tall", "Hello you all"},
		{"\u00a0", ""},
		{"Hello \u3000[sighs]", "Hello"},
		// Characters that cannot be seen.
		{"\u200b", ""},
		{"\ufeffHello\u200b", "Hello"},
		{"&lrm;Hello [sighs]\u200e", "Hello"},
		{"[sighs]\u200e", ""},
		{"\u202b- [sighs]\u202c\n- Hi", "Hi"},
		{"Hello\x00\x01", "Hello"},
		{"\u202bשלום!\u202c", "\u202bשלום!\u202c"},
	})
}

func Test_Merges_Cues_Shown_At_The_Same_Time(t *testing.T) {
	cues := newCues("NARRATOR: Hello", "<i>World</i>", "Separate")
	cues[1].Start, cues[1].End = cues[0].Start, cues[0].End
	cues[0].Text += " [sighs]"
	cues[1].Text = `{\an8}` + cues[1].Text

	cleaned, report := cleanCues(cues)

	assert.Equal(t, []string{"Hello\n<i>World</i>", "Separate"}, texts(cleaned))
	assert.Equal(t, Report{Cues: 3, Kept: 2, Merged: 1, Edited: 1, Descriptions: 1, Speakers: 1}, report)
	assert.Zero(t, report.Removed())
}

func Test_Report(t *testing.T) {
	_, report := cleanCues(newCues(
		"Hello", "[sighs]", "JOHN: [sighs] <b>Hi</b>", "♪ La\nla ♪", "- MARY: No.\n- <i>Yes.</i>", "Tom &amp; Jerry",
	))

	assert.Equal(t, Report{Cues: 6, Kept: 4, Edited: 3, Descriptions: 2, Speakers: 2, Lyrics: 2, Tags: 1}, report)
	assert.Equal(t, 2, report.Removed())
	assert.True(t, report.Changed())

	_, report = cleanCues(newCues("Hello", "<i>Bye</i>"))
	assert.Equal(t, Report{Cues: 2, Kept: 2}, report)
	assert.False(t, report.Changed())
}

// Whatever a file contains, programs must be able to read the result, in which there must not be anything empty.
func FuzzClean(f *testing.F) {
	for _, text := range []string{
		"Hello", "- [a]\n- <i>b</i>", "♪ a\nb ♪", "[a (b] c)", `{\an8}"[a]", b`, "JOHN [a]: b", "* a *\n# b #", ">> a\n>> b",
		"&amp;amp;&lt;i&gt;", "-\x00-[a]-", "「a」（b", "<i>-<br></i>\n\n-", ": \u200b [", "\xff♪[",
	} {
		f.Add(text, text)
	}
	f.Fuzz(func(t *testing.T, first, second string) {
		content := "1\n00:00:01,000 --> 00:00:02,000\n" + first + "\n\n2\n00:00:03,000 --> 00:00:04,000\n" + second + "\n"
		cleaned, report, err := Clean([]byte(content))
		if err != nil {
			return
		}

		cues, err := srt.Parse(cleaned)
		require.NoError(t, err)
		assert.Len(t, cues, report.Kept)
		assert.GreaterOrEqual(t, report.Removed(), 0)
		for _, cue := range cues {
			assert.NotContains(t, cue.Text, mark)
			for line := range strings.SplitSeq(cue.Text, "\n") {
				assert.NotEmpty(t, strings.TrimSpace(tagRegexp.ReplaceAllString(line, "")))
			}
		}
	})
}

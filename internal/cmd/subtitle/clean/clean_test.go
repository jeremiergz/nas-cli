package clean

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/internal/cleaner"
	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_Clean_Reports_What_Was_Done_To_Each_File(t *testing.T) {
	const times = "00:00:01,000 --> 00:00:02,000\n"
	dir := newDir(t, map[string]string{
		"a.eng.srt":      "1\n" + times + "JOHN: [sighs] Hi\n\n2\n00:00:03,000 --> 00:00:04,000\n♪ La la ♪\n",
		"b.srt":          "1\n" + times + "Hello\n",
		"season/c.srt":   "1\n" + times + "Tom &amp; Jerry\n",
		"d.srt":          "1\n" + times + "[music]\n",
		"not_a_subtitle": "[sighs]",
	})

	out, err := runClean(t, "--yes", dir)

	require.ErrorContains(t, err, "d.srt: no subtitle would be left", "errors must tell which file they are about")
	_, report, found := strings.Cut(out, "3 subtitles cleaned\n")
	require.True(t, found, out)
	lines := strings.Split(strings.TrimSpace(report), "\n")
	require.Len(t, lines, 4, report)
	assert.Contains(t, lines[0], "a.eng.srt  2 cues · 1 removed · 1 edited")
	assert.Contains(t, lines[1], "1 sound description · 1 speaker name · 1 lyric")
	assert.Contains(t, lines[2], "b.srt  1 cue · already clean")
	assert.Contains(t, lines[3], "season/c.srt  1 cue · 1 edited")

	assert.Equal(t, "\ufeff1\n"+times+"Hi\n", readFile(t, dir, "a.eng.srt"))
	assert.Equal(t, "\ufeff1\n"+times+"Tom & Jerry\n", readFile(t, dir, "season/c.srt"))
	assert.Equal(t, "1\n"+times+"[music]\n", readFile(t, dir, "d.srt"))
	assert.Equal(t, "[sighs]", readFile(t, dir, "not_a_subtitle"))
	assert.FileExists(t, filepath.Join(dir, "_a.eng.srt.bak"))
	assert.NoFileExists(t, filepath.Join(dir, "_d.srt.bak"))
}

func Test_Clean_Deletes_Originals(t *testing.T) {
	dir := newDir(t, map[string]string{"a.srt": "1\n00:00:01,000 --> 00:00:02,000\n[sighs] Hi\n"})

	_, err := runClean(t, "--yes", "--delete", dir)

	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(dir, "_a.srt.bak"))
}

func Test_Clean_Changes_Nothing_With_Dry_Run(t *testing.T) {
	const content = "1\n00:00:01,000 --> 00:00:02,000\n[sighs] Hi\n"
	dir := newDir(t, map[string]string{"a.srt": content})

	out, err := runClean(t, "--yes", "--dry-run", dir)

	require.NoError(t, err)
	assert.Contains(t, out, "a.srt")
	assert.NotContains(t, out, "cleaned")
	assert.Equal(t, content, readFile(t, dir, "a.srt"))
}

func Test_Report_Details(t *testing.T) {
	tests := map[string]struct {
		report   cleaner.Report
		changes  string
		findings string
	}{
		"everything": {
			report: cleaner.Report{
				Cues: 10, Kept: 7, Merged: 1, Edited: 4, Descriptions: 5, Speakers: 2, Lyrics: 3, Tags: 1,
			},
			changes:  "10 cues, 2 removed, 1 merged, 4 edited",
			findings: "5 sound descriptions, 2 speaker names, 3 lyrics, 1 formatting tag",
		},
		"only merged":   {report: cleaner.Report{Cues: 2, Kept: 1, Merged: 1}, changes: "2 cues, 1 merged"},
		"already clean": {report: cleaner.Report{Cues: 2, Kept: 2}, changes: "2 cues, already clean"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.changes, strings.Join(changes(tt.report), ", "))
			assert.Equal(t, tt.findings, strings.Join(findings(tt.report), ", "))
		})
	}
}

func runClean(t *testing.T, args ...string) (string, error) {
	t.Helper()
	wd := config.WD
	t.Cleanup(func() { config.WD = wd })

	out := new(strings.Builder)
	cmd := New()
	cmd.SetArgs(args)
	cmd.SetOut(out)
	cmd.SetErr(io.Discard)
	// As the root command does.
	cmd.SilenceUsage = true
	err := cmd.ExecuteContext(t.Context())
	return text.StripEscape(out.String()), err
}

func newDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

func readFile(t *testing.T, elements ...string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(elements...))
	require.NoError(t, err)
	return string(content)
}

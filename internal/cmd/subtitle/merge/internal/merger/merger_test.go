package merger

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/media"
)

// fakeMKVMerge answers --identify with one video and one English subtitle track, and creates the --output file.
const fakeMKVMerge = `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--identify" ]; then
    echo '{"tracks":[{"codec":"HEVC","id":0,"type":"video","properties":{}},{"codec":"SubRip/SRT","id":1,"type":"subtitles","properties":{"language":"eng"}}]}'
    exit 0
  fi
done
prev=""
for arg in "$@"; do
  if [ "$prev" = "--output" ]; then
    touch "$arg"
  fi
  prev="$arg"
done
exit 0
`

func installFakeMKVMerge(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mkvmerge"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func Test_Run_Merges_Subtitles_From_Video_Directory(t *testing.T) {
	installFakeMKVMerge(t, fakeMKVMerge)

	dir := filepath.Join(t.TempDir(), "Season 1")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Show - S01E01.mkv"), []byte("video"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Show - S01E01.eng.srt"), []byte("subs"), 0o644))

	files, err := media.Files(filepath.Dir(dir), []string{"mkv"}, true)
	require.NoError(t, err)
	require.Len(t, files, 1)

	p := New(files[0], files[0].Subtitles(), false).(*process)
	p.SetTracker(&progress.Tracker{Message: "test", Total: 100})

	require.NoError(t, p.Run(context.Background()))

	assert.FileExists(t, filepath.Join(dir, "Show - S01E01.mkv"))
	assert.NoFileExists(t, filepath.Join(dir, "Show - S01E01.eng.srt"))
	assert.NoFileExists(t, filepath.Join(dir, "_Show - S01E01.eng.srt.bak"))
}

func Test_Run_Restores_Files_When_Merge_Fails(t *testing.T) {
	failingMerge := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--identify" ]; then
    echo '{"tracks":[{"codec":"HEVC","id":0,"type":"video","properties":{}},{"codec":"SubRip/SRT","id":1,"type":"subtitles","properties":{"language":"eng"}}]}'
    exit 0
  fi
done
echo "merge exploded" >&2
exit 2
`
	installFakeMKVMerge(t, failingMerge)

	dir := t.TempDir()
	videoPath := filepath.Join(dir, "Movie (2001).mkv")
	subtitlePath := filepath.Join(dir, "Movie (2001).eng.srt")
	require.NoError(t, os.WriteFile(videoPath, []byte("video"), 0o644))
	require.NoError(t, os.WriteFile(subtitlePath, []byte("subs"), 0o644))

	files, err := media.Files(dir, []string{"mkv"}, false)
	require.NoError(t, err)
	require.Len(t, files, 1)

	p := New(files[0], files[0].Subtitles(), false).(*process)
	p.SetTracker(&progress.Tracker{Message: "test", Total: 100})

	assert.Error(t, p.Run(context.Background()))

	assert.FileExists(t, videoPath)
	assert.FileExists(t, subtitlePath)
	assert.NoFileExists(t, filepath.Join(dir, "_Movie (2001).mkv.bak"))
	assert.NoFileExists(t, filepath.Join(dir, "_Movie (2001).eng.srt.bak"))
}

func Test_Run_Saves_Other_Formats_As_MKV(t *testing.T) {
	tests := map[string]struct {
		script    string
		existing  string
		wantErr   string
		wantFiles []string
	}{
		"merged": {
			script:    fakeMKVMerge,
			wantFiles: []string{"Movie.mkv", "_Movie.eng.srt.bak", "_Movie.mp4.bak"},
		},
		"failed": {
			script:    strings.TrimSuffix(fakeMKVMerge, "exit 0\n") + "exit 2\n",
			wantErr:   "failed to run MKVMerge",
			wantFiles: []string{"Movie.eng.srt", "Movie.mp4"},
		},
		"existing file": {
			script:    fakeMKVMerge,
			existing:  "Movie.mkv",
			wantErr:   "already exists",
			wantFiles: []string{"Movie.eng.srt", "Movie.mkv", "Movie.mp4"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			installFakeMKVMerge(t, tt.script)
			dir := t.TempDir()
			for _, name := range []string{"Movie.mp4", "Movie.eng.srt", tt.existing} {
				if name != "" {
					require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
				}
			}
			files, err := media.Files(dir, []string{"mp4"}, false)
			require.NoError(t, err)

			err = New(files[0], files[0].Subtitles(), true).
				SetTracker(&progress.Tracker{Message: "test", Total: 100}).
				Run(t.Context())
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}

			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Equal(t, tt.wantFiles, lo.Map(entries, func(e os.DirEntry, _ int) string { return e.Name() }))
		})
	}
}

func Test_ComputeMergeOptions_Orders_Subtitles_By_Language(t *testing.T) {
	// Subtitle files hold a single track. The video holds a German and a Spanish subtitle track.
	installFakeMKVMerge(t, `#!/bin/sh
for input in "$@"; do :; done
case "$input" in
  *.srt.bak) echo '{"tracks":[{"codec":"SubRip/SRT","id":0,"type":"subtitles","properties":{}}]}' ;;
  *) echo '{"tracks":[{"codec":"HEVC","id":0,"type":"video","properties":{}},{"codec":"SubRip/SRT","id":1,"type":"subtitles","properties":{"language":"spa"}},{"codec":"SubRip/SRT","id":2,"type":"subtitles","properties":{"language":"ger"}}]}' ;;
esac
`)

	subtitles := map[string][]media.Subtitle{
		"eng": {{Name: "m.eng.srt"}},
		"fre": {{Name: "m.fre.srt"}, {Name: "m.fre.forced.srt", Kind: media.SubtitleKindForced}},
		"ita": {{Name: "m.ita.srt"}},
		"spa": {{Name: "m.spa.forced.srt", Kind: media.SubtitleKindForced}},
	}

	for range 10 {
		dir := t.TempDir()
		for _, subs := range subtitles {
			for _, sub := range subs {
				require.NoError(t, os.WriteFile(filepath.Join(dir, sub.Name), nil, 0o600))
			}
		}

		options, _, _, err := computeMergeOptions(t.Context(), filepath.Join(dir, "m.mkv"), filepath.Join(dir, "_m.mkv.bak"), nil, subtitles)
		require.NoError(t, err)

		index := slices.Index(options, "--track-order")
		require.GreaterOrEqual(t, index, 0)
		// Inputs: 0 eng, 1 fre, 2 fre forced, 3 ita, 4 spa forced, 5 video.
		assert.Equal(t, "5:0,2:0,1:0,0:0,3:0,4:0,5:1,5:2", options[index+1])
	}
}

func Test_Run_Accepts_Warnings_But_Keeps_Originals(t *testing.T) {
	installFakeMKVMerge(t, `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--identify" ]; then
    echo '{"tracks":[{"codec":"HEVC","id":0,"type":"video","properties":{}}]}'
    exit 0
  fi
done
echo merged > "$3"
echo "#GUI#warning entries will be sorted"
exit 1
`)

	dir := t.TempDir()
	videoPath := filepath.Join(dir, "Movie (2001).mkv")
	require.NoError(t, os.WriteFile(videoPath, []byte("video"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Movie (2001).eng.srt"), []byte("subs"), 0o600))
	files, err := media.Files(dir, []string{"mkv"}, false)
	require.NoError(t, err)

	p := New(files[0], files[0].Subtitles(), false).(*process)
	p.SetTracker(&progress.Tracker{Message: "test", Total: 100})
	require.NoError(t, p.Run(t.Context()))

	content, err := os.ReadFile(videoPath)
	require.NoError(t, err)
	assert.Equal(t, "merged\n", string(content))
	assert.FileExists(t, filepath.Join(dir, "_Movie (2001).mkv.bak"))
	assert.FileExists(t, filepath.Join(dir, "_Movie (2001).eng.srt.bak"))
	assert.Contains(t, p.tracker.Message, "entries will be sorted")
	assert.Contains(t, p.tracker.Message, "original files kept")
}

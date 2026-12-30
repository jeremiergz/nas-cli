package media

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFiles(t *testing.T) {
	dir := t.TempDir()

	names := []string{"video1.mkv", "video2.mkv", "video3.mkv"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatalf("failed to create temp file %s: %v", name, err)
		}
	}

	// Also create a non-matching file to verify filtering.
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), nil, 0644); err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}

	files, err := Files(dir, []string{"mkv"}, false)
	if err != nil {
		t.Fatalf("Files() returned error: %v", err)
	}

	if len(files) != len(names) {
		t.Fatalf("expected %d files, got %d", len(names), len(files))
	}

	for i, f := range files {
		if f.Basename() != names[i] {
			t.Errorf("expected basename %q, got %q", names[i], f.Basename())
		}
		if f.Extension() != "mkv" {
			t.Errorf("expected extension %q, got %q", "mkv", f.Extension())
		}
		if f.FilePath() != filepath.Join(dir, names[i]) {
			t.Errorf("expected file path %q, got %q", filepath.Join(dir, names[i]), f.FilePath())
		}
	}
}

func TestFileSubtitles(t *testing.T) {
	tests := []struct {
		name          string
		videoFile     string
		neighborFiles []string
		filterLangs   []string
		wantSubtitles map[string][]Subtitle
	}{
		{
			name:      "finds matching subtitles",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"movie.eng.srt",
				"movie.spa.srt",
			},
			wantSubtitles: map[string][]Subtitle{
				"eng": {{Kind: SubtitleKindFull, Name: "movie.eng.srt"}},
				"spa": {{Kind: SubtitleKindFull, Name: "movie.spa.srt"}},
			},
		},
		{
			name:          "no subtitles present",
			videoFile:     "movie.mkv",
			wantSubtitles: map[string][]Subtitle{},
		},
		{
			name:      "ignores non-srt files",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"movie.eng.sub",
				"movie.eng.txt",
			},
			wantSubtitles: map[string][]Subtitle{},
		},
		{
			name:      "ignores subtitles for different video",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"other.eng.srt",
			},
			wantSubtitles: map[string][]Subtitle{},
		},
		{
			name:      "filters by language",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"movie.eng.srt",
				"movie.spa.srt",
				"movie.fra.srt",
			},
			filterLangs: []string{"eng", "fra"},
			wantSubtitles: map[string][]Subtitle{
				"eng": {{Kind: SubtitleKindFull, Name: "movie.eng.srt"}},
				"fra": {{Kind: SubtitleKindFull, Name: "movie.fra.srt"}},
			},
		},
		{
			name:      "empty language filter uses all languages",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"movie.eng.srt",
				"movie.spa.srt",
			},
			filterLangs: []string{},
			wantSubtitles: map[string][]Subtitle{
				"eng": {{Kind: SubtitleKindFull, Name: "movie.eng.srt"}},
				"spa": {{Kind: SubtitleKindFull, Name: "movie.spa.srt"}},
			},
		},
		{
			name:      "should ignore diacritics and case when matching subtitles",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"móvíé.ENG.srt",
				"MÓVÍÉ.spa.srt",
			},
			wantSubtitles: map[string][]Subtitle{
				"eng": {{Kind: SubtitleKindFull, Name: "móvíé.ENG.srt"}},
				"spa": {{Kind: SubtitleKindFull, Name: "MÓVÍÉ.spa.srt"}},
			},
		},
		{
			name:      "finds forced subtitles",
			videoFile: "movie.mkv",
			neighborFiles: []string{
				"movie.fre.srt",
				"movie.fre.forced.srt",
				"movie.eng.forced.srt",
			},
			wantSubtitles: map[string][]Subtitle{
				"fre": {
					{Kind: SubtitleKindForced, Name: "movie.fre.forced.srt"},
					{Kind: SubtitleKindFull, Name: "movie.fre.srt"},
				},
				"eng": {{Kind: SubtitleKindForced, Name: "movie.eng.forced.srt"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()

			videoPath := filepath.Join(dir, tt.videoFile)
			if err := os.WriteFile(videoPath, nil, 0644); err != nil {
				t.Fatalf("failed to create video file: %v", err)
			}
			for _, name := range tt.neighborFiles {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
					t.Fatalf("failed to create file %s: %v", name, err)
				}
			}

			basename := filepath.Base(tt.videoFile)
			ext := filepath.Ext(basename)[1:]
			f, err := newFile(basename, ext, videoPath)
			if err != nil {
				t.Fatalf("newFile() returned error: %v", err)
			}

			got := f.Subtitles(tt.filterLangs...)
			if len(got) != len(tt.wantSubtitles) {
				t.Fatalf("expected %d subtitles, got %d: %v", len(tt.wantSubtitles), len(got), got)
			}
			for lang, wantSubs := range tt.wantSubtitles {
				gotSubs := got[lang]
				if len(gotSubs) != len(wantSubs) {
					t.Errorf("lang %q: expected %d subtitles, got %d: %+v", lang, len(wantSubs), len(gotSubs), gotSubs)
					continue
				}
				for i, wantSub := range wantSubs {
					if gotSubs[i] != wantSub {
						t.Errorf("lang %q[%d]: expected %+v, got %+v", lang, i, wantSub, gotSubs[i])
					}
				}
			}
		})
	}
}

func TestFileSubtitlesWithExtension(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"movie.mkv", "movie.fre.ass", "movie.eng.srt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatalf("failed to create file %s: %v", name, err)
		}
	}

	video, err := newFile("movie.mkv", "mkv", filepath.Join(dir, "movie.mkv"))
	if err != nil {
		t.Fatal(err)
	}

	if filtered := video.SubtitlesWithExtension("ass", "zzz"); len(filtered) != 0 {
		t.Errorf("SubtitlesWithExtension() with another language = %+v, want none", filtered)
	}

	got := video.SubtitlesWithExtension("ass")
	want := map[string][]Subtitle{
		"fre": {{Kind: SubtitleKindFull, Name: "movie.fre.ass"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SubtitlesWithExtension() = %+v, want %+v", got, want)
	}
}

func TestKindString(t *testing.T) {
	tests := []struct {
		kind Kind
		want string
	}{
		{KindAnime, "anime"},
		{KindMovie, "movie"},
		{KindTVShow, "tvshow"},
	}
	for _, tt := range tests {
		if got := tt.kind.String(); got != tt.want {
			t.Errorf("Kind(%q).String() = %q, want %q", tt.kind, got, tt.want)
		}
	}
}

func TestFileSetFilePath(t *testing.T) {
	f, err := newFile("video.mkv", "mkv", "/tmp/video.mkv")
	if err != nil {
		t.Fatalf("newFile() error: %v", err)
	}

	f.SetFilePath("/other/dir/renamed.avi")

	if f.Basename() != "renamed.avi" {
		t.Errorf("Basename() = %q, want %q", f.Basename(), "renamed.avi")
	}
	if f.Extension() != "avi" {
		t.Errorf("Extension() = %q, want %q", f.Extension(), "avi")
	}
	if f.FilePath() != "/other/dir/renamed.avi" {
		t.Errorf("FilePath() = %q, want %q", f.FilePath(), "/other/dir/renamed.avi")
	}
	if f.Name() != "renamed" {
		t.Errorf("Name() = %q, want %q", f.Name(), "renamed")
	}
}

func TestFileSetFilePath_EmptyPanics(t *testing.T) {
	f, _ := newFile("video.mkv", "mkv", "/tmp/video.mkv")

	defer func() {
		if r := recover(); r == nil {
			t.Error("SetFilePath(\"\") did not panic")
		}
	}()
	f.SetFilePath("")
}

func TestFileNew_EmptyFilePath(t *testing.T) {
	_, err := newFile("video.mkv", "mkv", "")
	if err != ErrEmptyFilePath {
		t.Errorf("newFile() error = %v, want %v", err, ErrEmptyFilePath)
	}
}

func TestFileID(t *testing.T) {
	f1, _ := newFile("a.mkv", "mkv", "/tmp/a.mkv")
	f2, _ := newFile("b.mkv", "mkv", "/tmp/b.mkv")

	if f1.ID() == f2.ID() {
		t.Error("two files should have distinct UUIDs")
	}
}

func TestFiles_EmptyDirectory(t *testing.T) {
	dir := t.TempDir()

	files, err := Files(dir, []string{"mkv"}, false)
	if err != nil {
		t.Fatalf("Files() returned error: %v", err)
	}

	if len(files) != 0 {
		t.Fatalf("expected 0 files, got %d", len(files))
	}
}

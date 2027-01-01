package sync

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/srt"
	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

func TestOutputSubtitleName(t *testing.T) {
	tests := []struct {
		video    string
		language string
		forced   bool
		want     string
	}{
		{video: "Movie.mkv", language: "fre", want: "Movie.fre.srt"},
		{video: "Movie.mkv", language: "fre", forced: true, want: "Movie.fre.forced.srt"},
		{video: "Movie.mkv", want: "Movie.srt"},
	}
	for _, test := range tests {
		if got := outputSubtitleName(test.video, test.language, test.forced); got != test.want {
			t.Errorf("outputSubtitleName(%q, %q, %t) = %q, want %q", test.video, test.language, test.forced, got, test.want)
		}
	}
}

func TestMatchingSubtitles(t *testing.T) {
	tests := []struct {
		name         string
		files        []string
		want         []syncJob
		wantUnpaired []unpairedSubtitles
	}{
		{
			name: "named after videos",
			files: []string{
				"Movie A.mkv", "Movie A.eng.srt", "Movie A.fra.srt", "Movie A.fre.forced.srt",
				"Movie B.mkv", "Movie B.spa.srt",
			},
			want: []syncJob{
				{video: "Movie A.mkv", subtitle: "Movie A.eng.srt", language: "eng"},
				{video: "Movie A.mkv", subtitle: "Movie A.fra.srt", language: "fra"},
				{video: "Movie A.mkv", subtitle: "Movie A.fre.forced.srt", language: "fre", forced: true},
				{video: "Movie B.mkv", subtitle: "Movie B.spa.srt", language: "spa"},
			},
		},
		{
			name: "in alphabetical order for each language",
			files: []string{
				"Everwood - Pilot.mkv", "everwood - The Great Doctor.mkv",
				"a.eng.srt", "B.eng.srt",
				// Both codes are for the same language.
				"x 1.fra.srt", "x 2.fre.srt",
				"1.fre.forced.srt", "2.fre.forced.srt",
			},
			want: []syncJob{
				{video: "Everwood - Pilot.mkv", subtitle: "a.eng.srt", language: "eng"},
				{video: "Everwood - Pilot.mkv", subtitle: "x 1.fra.srt", language: "fra"},
				{video: "Everwood - Pilot.mkv", subtitle: "1.fre.forced.srt", language: "fre", forced: true},
				{video: "everwood - The Great Doctor.mkv", subtitle: "B.eng.srt", language: "eng"},
				{video: "everwood - The Great Doctor.mkv", subtitle: "2.fre.forced.srt", language: "fre", forced: true},
				{video: "everwood - The Great Doctor.mkv", subtitle: "x 2.fre.srt", language: "fre"},
			},
		},
		{
			name:  "in alphabetical order with videos that have none",
			files: []string{"A.mkv", "B.mkv", "C.mkv", "B.eng.srt", "x 1.eng.srt", "x 2.eng.srt"},
			want: []syncJob{
				{video: "A.mkv", subtitle: "x 1.eng.srt", language: "eng"},
				{video: "B.mkv", subtitle: "B.eng.srt", language: "eng"},
				{video: "C.mkv", subtitle: "x 2.eng.srt", language: "eng"},
			},
		},
		{
			name: "not as many subtitles as videos",
			files: []string{
				"A.mkv", "B.mkv", "C.mkv", "C.eng.srt",
				"x 1.eng.srt",
				"x 1.fre.srt", "x 2.fre.srt", "x 3.fre.srt", "x 4.fre.srt",
			},
			want: []syncJob{{video: "C.mkv", subtitle: "C.eng.srt", language: "eng"}},
			wantUnpaired: []unpairedSubtitles{
				{kind: subtitleKind{language: "eng"}, subtitles: 1, videos: 2},
				{kind: subtitleKind{language: "fre"}, subtitles: 4, videos: 3},
			},
		},
		{
			name:         "originals left after synchronizing",
			files:        []string{"A.mkv", "A.eng.srt", "x 1.eng.srt"},
			want:         []syncJob{{video: "A.mkv", subtitle: "A.eng.srt", language: "eng"}},
			wantUnpaired: []unpairedSubtitles{{kind: subtitleKind{language: "eng"}, subtitles: 1}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range test.files {
				if err := os.WriteFile(filepath.Join(dir, file), nil, 0600); err != nil {
					t.Fatalf("create %s: %v", file, err)
				}
			}
			videos, err := media.Files(dir, []string{"mkv"}, false)
			if err != nil {
				t.Fatal(err)
			}
			subtitleFiles, err := fsutil.List(dir, []string{"srt"}, nil, false)
			if err != nil {
				t.Fatal(err)
			}

			jobs, unpaired := matchingSubtitles(videos, subtitleFiles, "srt")

			if !slices.Equal(jobs, test.want) {
				t.Errorf("matchingSubtitles() = %+v, want %+v", jobs, test.want)
			}
			if !slices.Equal(unpaired, test.wantUnpaired) {
				t.Errorf("matchingSubtitles() unpaired = %+v, want %+v", unpaired, test.wantUnpaired)
			}
		})
	}
}

func TestSupportedJobs(t *testing.T) {
	jobs := []syncJob{
		{subtitle: "Movie.fra.srt", language: "fra"},
		{subtitle: "Movie.eng.srt", language: "eng"},
		{subtitle: "Movie.spa.srt", language: "spa"},
	}

	got := supportedJobs(jobs, "")
	want := []syncJob{
		{subtitle: "Movie.fra.srt", language: "fre"},
		{subtitle: "Movie.eng.srt", language: "eng"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("supportedJobs() = %+v, want %+v", got, want)
	}

	if got := supportedJobs(jobs, "fr"); len(got) != 3 || got[2].language != "fre" {
		t.Errorf("supportedJobs() = %+v, want all subtitles in French", got)
	}
}

func TestCheckOutputs(t *testing.T) {
	jobs := []syncJob{
		{video: "Movie.mkv", subtitle: "Movie.fra.srt", language: "fre"},
		{video: "Movie.mkv", subtitle: "Movie.fre.forced.srt", language: "fre", forced: true},
	}
	if err := checkOutputs(jobs); err != nil {
		t.Errorf("checkOutputs() = %v, want no error", err)
	}

	jobs = append(jobs, syncJob{video: "Movie.mkv", subtitle: "Movie.fre.srt", language: "fre"})
	if err := checkOutputs(jobs); err == nil {
		t.Error("checkOutputs() = nil, want an error as both files would be saved as Movie.fre.srt")
	}
}

func TestWithoutReplacements(t *testing.T) {
	jobs := []syncJob{
		{video: "Movie.mkv", subtitle: "Movie.fra.srt", language: "fre"},
		{video: "Movie.mkv", subtitle: "movie.eng.srt", language: "eng"},
		{video: "Other.mkv", subtitle: "Other.fra.srt", language: "fre"},
	}
	// Movie.fre.srt is not synchronized: it was skipped, or is used as a reference.
	files := []string{"Movie.fra.srt", "Movie.fre.srt", "movie.eng.srt", "Other.fra.srt"}

	if got := withoutReplacements(jobs, files); !slices.Equal(got, jobs[1:]) {
		t.Errorf("withoutReplacements() = %+v, want %+v", got, jobs[1:])
	}
}

func TestWithSynchronizedReferences(t *testing.T) {
	full := syncJob{video: "Movie.mkv", subtitle: "Movie.fra.srt", language: "fre"}
	forced := syncJob{video: "Movie.mkv", subtitle: "Movie.fre.forced.srt", language: "fre", forced: true}
	forced.reference = synchronizedReference(full)

	if got, want := withSynchronizedReferences([]syncJob{full, forced}), []syncJob{full, forced}; !slices.Equal(got, want) {
		t.Errorf("withSynchronizedReferences() = %+v, want %+v", got, want)
	}
	if got := withSynchronizedReferences([]syncJob{forced}); len(got) != 0 {
		t.Errorf("withSynchronizedReferences() = %+v, want none as Movie.fre.srt will not be synchronized", got)
	}
}

// testSubtitles returns numbered subtitles, only keeping some of them.
func testSubtitles(offset time.Duration, isKept func(i int) bool) []byte {
	var cues []srt.Cue
	at := offset
	for i := range 200 {
		at += time.Duration(4+i*i%7) * time.Second
		if isKept(i) {
			cues = append(cues, srt.Cue{Start: at, End: at + 2*time.Second, Text: strconv.Itoa(1000 + i)})
		}
	}
	return srt.Format(cues)
}

func TestProcessMatchesForcedSubtitlesAgainstSynchronizedOnes(t *testing.T) {
	isAny := func(int) bool { return true }
	isForced := func(i int) bool { return i%20 == 3 }

	previousWD, previousUID, previousGID := config.WD, config.UID, config.GID
	previousMaxParallel := maxParallel
	t.Cleanup(func() {
		config.WD, config.UID, config.GID = previousWD, previousUID, previousGID
		maxParallel = previousMaxParallel
	})
	config.UID, config.GID = os.Getuid(), os.Getgid()

	full := syncJob{video: "Movie.mkv", subtitle: "Movie.fra.srt", language: "fre"}
	full.reference = fileReference(syncJob{subtitle: "Movie.eng.srt", language: "eng"})
	forced := syncJob{video: "Movie.mkv", subtitle: "Movie.fre.forced.srt", language: "fre", forced: true}
	forced.reference = synchronizedReference(full)

	for _, parallel := range []int{1, 2} {
		for _, isReferenceValid := range []bool{true, false} {
			t.Run(fmt.Sprintf("parallel=%d,valid=%t", parallel, isReferenceValid), func(t *testing.T) {
				maxParallel = parallel
				config.WD = t.TempDir()
				files := map[string][]byte{
					"Movie.fra.srt":        testSubtitles(time.Minute, isAny),
					"Movie.fre.forced.srt": testSubtitles(30*time.Second, isForced),
				}
				if isReferenceValid {
					files["Movie.eng.srt"] = testSubtitles(0, isAny)
				}
				for name, content := range files {
					if err := os.WriteFile(filepath.Join(config.WD, name), content, 0600); err != nil {
						t.Fatal(err)
					}
				}

				err := process(t.Context(), io.Discard, []syncJob{full, forced}, map[string]videoInfo{}, "")

				want := testSubtitles(0, isForced)
				if !isReferenceValid {
					want = files["Movie.fre.forced.srt"]
					if err == nil || !strings.Contains(err.Error(), "Movie.fre.srt was not synchronized") {
						t.Errorf("process() = %v, want an error about Movie.fre.srt", err)
					}
				} else if err != nil {
					t.Fatalf("process() = %v, want no error", err)
				}
				got, err := os.ReadFile(filepath.Join(config.WD, "Movie.fre.forced.srt"))
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != string(want) {
					t.Errorf("forced subtitles = %s, want %s", got, want)
				}
			})
		}
	}
}

func TestProbeVideosSkipsUnreadableVideos(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ffprobe is replaced by a shell script")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in *Broken.mkv) echo "Invalid data" >&2; exit 1 ;; esac
echo '{"format": {"duration": "60"}}'
`
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	previousWD := config.WD
	config.WD = dir
	t.Cleanup(func() { config.WD = previousWD })

	jobs := []syncJob{
		{video: "Broken.mkv", subtitle: "Broken.eng.srt"},
		{video: "Broken.mkv", subtitle: "Broken.fre.srt"},
		{video: "Movie.mkv", subtitle: "Movie.eng.srt"},
	}
	got, videos := probeVideos(t.Context(), jobs)
	if !slices.Equal(got, jobs[2:]) {
		t.Errorf("probeVideos() = %+v, want %+v", got, jobs[2:])
	}
	if len(videos) != 1 || videos["Movie.mkv"].duration != time.Minute {
		t.Errorf("probeVideos() videos = %+v, want only Movie.mkv", videos)
	}
}

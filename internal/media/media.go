package media

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/samber/lo"

	"github.com/jeremiergz/nas-cli/internal/image"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	ErrEmptyFilePath = errors.New("file path cannot be empty")
)

type Kind string

const (
	KindAnime  Kind = "anime"
	KindMovie  Kind = "movie"
	KindTVShow Kind = "tvshow"
)

func (k Kind) String() string {
	return string(k)
}

type MediaFile interface {
	Basename() string
	Extension() string
	FilePath() string
	FullName() string
	ID() uuid.UUID
	Name() string
	SetFilePath(path string)
	Subtitles(languages ...string) map[string][]Subtitle
}

// SubtitleKind distinguishes full from forced subtitle tracks.
type SubtitleKind string

const (
	SubtitleKindFull   SubtitleKind = "full"
	SubtitleKindForced SubtitleKind = "forced"
)

// Subtitle represents a single subtitle file associated with a video.
type Subtitle struct {
	// Kind indicates whether this is a full or forced subtitle track.
	Kind SubtitleKind
	// Name is the subtitle filename.
	Name string
}

type file struct {
	basename  string
	extension string
	filePath  string
	id        uuid.UUID
	subtitles map[string]map[string][]Subtitle
}

func newFile(basename, extension, filePath string) (*file, error) {
	if filePath == "" {
		return nil, ErrEmptyFilePath
	}
	return &file{
		id:        uuid.New(),
		basename:  basename,
		extension: extension,
		filePath:  filePath,
	}, nil
}

func (f *file) Basename() string {
	return f.basename
}

func (f *file) Extension() string {
	return f.extension
}

func (f *file) FilePath() string {
	return f.filePath
}

func (f *file) FullName() string {
	return f.basename
}

func (f *file) ID() uuid.UUID {
	return f.id
}

func (f *file) Name() string {
	return f.basename[:len(f.basename)-len(filepath.Ext(f.basename))]
}

func (f *file) SetFilePath(path string) {
	if path == "" {
		panic(ErrEmptyFilePath)
	}
	f.basename = filepath.Base(path)
	f.extension = strings.TrimPrefix(filepath.Ext(path), ".")
	f.filePath = path
	f.subtitles = nil
}

func (f *file) Subtitles(languages ...string) map[string][]Subtitle {
	return f.subtitlesWithExtension(util.AcceptedSubtitleExtension, languages...)
}

// SubtitlesWithExtension returns matching subtitle files with the given extension.
// If languages are given, subtitles in other languages are left out.
func (f *file) SubtitlesWithExtension(extension string, languages ...string) map[string][]Subtitle {
	return f.subtitlesWithExtension(extension, languages...)
}

func (f *file) subtitlesWithExtension(extension string, languages ...string) map[string][]Subtitle {
	extension = strings.TrimPrefix(strings.ToLower(extension), ".")
	normalizedLanguages := make([]string, 0, len(languages))
	for _, language := range languages {
		normalizedLanguages = append(normalizedLanguages, strings.ToLower(language))
	}
	if f.subtitles == nil {
		f.subtitles = map[string]map[string][]Subtitle{}
	}
	if _, ok := f.subtitles[extension]; !ok {
		subtitles := map[string][]Subtitle{}

		files, err := os.ReadDir(filepath.Dir(f.FilePath()))
		if err == nil {
			videoName := util.RemoveDiacritics(strings.ToLower(f.Name()))
			subtitleExtension := fmt.Sprintf(".%s", extension)

			for _, file := range files {
				if file.IsDir() {
					continue
				}

				filename := file.Name()
				if !strings.EqualFold(filepath.Ext(filename), subtitleExtension) {
					continue
				}

				// Strip the subtitle extension to get "<name>.<lang>[.forced]".
				withoutExt := strings.TrimSuffix(filename, filepath.Ext(filename))
				forced := strings.HasSuffix(strings.ToLower(withoutExt), ".forced")
				if forced {
					withoutExt = withoutExt[:len(withoutExt)-len(".forced")]
				}
				lastDot := strings.LastIndex(withoutExt, ".")
				if lastDot < 0 {
					continue
				}

				subtitleName := withoutExt[:lastDot]
				languageCode := strings.ToLower(withoutExt[lastDot+1:])
				if len(languageCode) != 3 {
					continue
				}

				normalizedSubName := util.RemoveDiacritics(strings.ToLower(subtitleName))
				if normalizedSubName == videoName {
					kind := SubtitleKindFull
					if forced {
						kind = SubtitleKindForced
					}
					subtitles[languageCode] = append(subtitles[languageCode], Subtitle{Kind: kind, Name: filename})
				}
			}
		}
		f.subtitles[extension] = subtitles
	}

	subtitles := map[string][]Subtitle{}
	for language, entries := range f.subtitles[extension] {
		if len(normalizedLanguages) > 0 && !slices.Contains(normalizedLanguages, strings.ToLower(language)) {
			continue
		}
		subtitles[language] = entries
	}
	return subtitles
}

var (
	_ MediaFile = (*File)(nil)
)

type File struct {
	*file
}

// Lists files in given folder.
//
// Result can be filtered by extensions.
func Files(wd string, extensions []string, recursive bool) ([]*File, error) {
	toProcess, err := fsutil.List(wd, extensions, nil, recursive)
	if err != nil {
		return nil, err
	}
	files := []*File{}
	for _, path := range toProcess {
		basename := filepath.Base(path)
		extension := strings.TrimPrefix(filepath.Ext(basename), ".")

		f, err := newFile(basename, extension, filepath.Join(wd, path))
		if err != nil {
			return nil, err
		}

		files = append(files, &File{
			file: f,
		})
	}
	return files, nil
}

// isImageFileName reports whether the file name has a supported image extension.
func isImageFileName(name string) bool {
	extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return slices.Contains(util.AcceptedImageExtensions, extension)
}

// imageLister lists image files, reading each directory only once.
type imageLister map[string][]string

// fileNames returns the names of the image files in dir.
func (l imageLister) fileNames(dir string) ([]string, error) {
	if names, ok := l[dir]; ok {
		return names, nil
	}

	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	names := []string{}
	for _, file := range files {
		if !file.IsDir() && isImageFileName(file.Name()) {
			names = append(names, file.Name())
		}
	}
	l[dir] = names

	return names, nil
}

// baseImages lists the background and poster images named exactly "<referenceName>.background" (or ".bg")
// and "<referenceName>.poster" (or ".pt") in dir.
func (l imageLister) baseImages(dir, referenceName string) (imageFiles []*image.Image, err error) {
	names, err := l.fileNames(dir)
	if err != nil {
		return nil, err
	}

	for _, name := range names {
		suffix, ok := strings.CutPrefix(strings.TrimSuffix(name, filepath.Ext(name)), referenceName)
		if !ok {
			continue
		}

		filePath := filepath.Join(dir, name)
		switch suffix {
		case ".background", ".bg":
			imageFiles = append(imageFiles, image.New("background", filePath, image.KindBackground))
		case ".poster", ".pt":
			imageFiles = append(imageFiles, image.New("poster", filePath, image.KindPoster))
		}

		if len(imageFiles) == 2 {
			break
		}
	}

	return imageFiles, nil
}

// Prints given files array as a tree.
func PrintFiles(out io.Writer, wd string, files []*File) {
	lw := cmdutil.NewListWriter()
	filesCount := len(files)

	lw.AppendItem(
		fmt.Sprintf(
			"%s (%d %s)",
			wd,
			filesCount,
			lo.Ternary(filesCount <= 1, "file", "files"),
		),
	)

	lw.Indent()
	for _, f := range files {
		lw.AppendItem(f.Basename())
	}

	fmt.Fprintln(out, lw.Render())
}

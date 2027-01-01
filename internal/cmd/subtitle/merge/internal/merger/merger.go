package merger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

var (
	_ svc.Runnable = (*process)(nil)
)

type process struct {
	file         *media.File
	keepOriginal bool
	subtitles    map[string][]media.Subtitle
	tracker      *progress.Tracker
	w            io.Writer
}

// New returns a process that merges given subtitles, indexed by language, into the video file.
func New(file *media.File, subtitles map[string][]media.Subtitle, keepOriginal bool) svc.Runnable {
	return &process{
		file:         file,
		keepOriginal: keepOriginal,
		subtitles:    subtitles,
		w:            os.Stdout,
	}
}

type backup struct {
	currentPath  string
	originalPath string
}

func (p *process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	outputFilePath := OutputPath(p.file.FilePath())
	if outputFilePath != p.file.FilePath() && fsutil.Exists(outputFilePath) {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("%s already exists", outputFilePath)
	}

	videoFileBackupPath := fsutil.BackupPath(p.file.FilePath())
	err := os.Rename(p.file.FilePath(), videoFileBackupPath)
	if err != nil {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("failed to rename video file: %w", err)
	}
	backups := []backup{
		{currentPath: videoFileBackupPath, originalPath: p.file.FilePath()},
	}

	options, backups, removedPGS, err := computeMergeOptions(ctx, outputFilePath, videoFileBackupPath, backups, p.subtitles)
	if err != nil {
		p.tracker.MarkAsErrored()
		return errors.Join(err, restoreBackups(backups))
	}
	merge := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	merge.Stdout = bufOut
	merge.Stderr = bufErr

	if err = merge.Start(); err != nil {
		p.tracker.MarkAsErrored()
		return errors.Join(fmt.Errorf("failed to start MKVMerge: %w", err), restoreBackups(backups))
	}

	cmdutil.WatchProgress(p.tracker, bufOut, func(output string) {
		if progress, err := cmdutil.GetMKVMergeProgress(output); err == nil {
			p.tracker.SetValue(int64(progress))
		}
	})

	warnings, err := cmdutil.MKVToolNixWarnings(ctx, merge.Wait(), bufOut)
	if err != nil {
		p.tracker.MarkAsErrored()
		return errors.Join(
			util.ErrorFromStrings(
				fmt.Errorf("failed to run MKVMerge: %w", err),
				bufOut.Messages(),
				bufErr.String(),
			),
			undoMerge(outputFilePath, backups),
		)
	}

	if err := fsutil.SetOwnerAndMode(outputFilePath, config.UID, config.GID, config.FileMode); err != nil {
		p.tracker.MarkAsErrored()
		return errors.Join(err, undoMerge(outputFilePath, backups))
	}

	// The merged file may be flawed when there are warnings, so the originals are kept.
	if !p.keepOriginal && len(warnings) == 0 {
		if err := removeBackups(backups); err != nil {
			p.tracker.MarkAsErrored()
			return err
		}
	}

	if removedPGS > 0 {
		cmdutil.AddTrackerNotice(p.tracker, "removed "+ui.Count(removedPGS, "PGS subtitle"))
	}
	for _, warning := range warnings {
		cmdutil.AddTrackerNotice(p.tracker, warning)
	}
	if !p.keepOriginal && len(warnings) > 0 {
		cmdutil.AddTrackerNotice(p.tracker, "original files kept")
	}

	p.tracker.MarkAsDone()
	return nil
}

// OutputPath returns the path of the merged file. It is always an MKV file, as this is all that MKVMerge writes.
func OutputPath(videoFilePath string) string {
	extension := filepath.Ext(videoFilePath)
	if strings.EqualFold(extension, "."+util.ExtensionMKV) {
		return videoFilePath
	}
	return strings.TrimSuffix(videoFilePath, extension) + "." + util.ExtensionMKV
}

// Holds forced and full subtitle track entries for a single language.
type subtitleGroup struct {
	lang   string
	forced []string
	full   []string
}

// undoMerge removes the incomplete output file, then restores the original files.
func undoMerge(outputFilePath string, backups []backup) error {
	_ = os.Remove(outputFilePath)
	return restoreBackups(backups)
}

// restoreBackups moves every backed-up file back to its original path.
func restoreBackups(backups []backup) error {
	var errs []error
	for _, b := range backups {
		errs = append(errs, fsutil.Restore(b.originalPath, b.currentPath))
	}
	return errors.Join(errs...)
}

// removeBackups deletes the backed-up files once the merge has succeeded.
func removeBackups(backups []backup) error {
	var errs []error
	for _, b := range backups {
		if err := os.Remove(b.currentPath); err != nil {
			errs = append(errs, fmt.Errorf("failed to remove backup %s: %w", b.currentPath, err))
		}
	}
	return errors.Join(errs...)
}

// Builds mkvmerge options and identifies tracks to compute --track-order.
func computeMergeOptions(
	ctx context.Context,
	outputFilePath string,
	videoFileBackupPath string,
	backups []backup,
	subtitles map[string][]media.Subtitle,
) ([]string, []backup, int, error) {
	// We'll assemble input-specific args separately so we can place global flags
	// like --track-order and --tracks before the input files.
	options := []string{"--gui-mode", "--output", outputFilePath}
	inputFiles := []string{}
	langByFile := map[string]string{}
	forcedFiles := map[string]bool{}
	inputArgs := []string{}

	// Subtitles and backups live next to the video file, so they stay on the same directory.
	videoDir := filepath.Dir(outputFilePath)
	var renameErr error

	addInput := func(lang, filename string, forced bool) {
		subtitleFilePath := filepath.Join(videoDir, filename)
		subtitleFileBackupPath := fsutil.BackupPath(subtitleFilePath)
		if err := os.Rename(subtitleFilePath, subtitleFileBackupPath); err != nil {
			renameErr = errors.Join(renameErr, fmt.Errorf("failed to back up subtitle %s: %w", filename, err))
			return
		}
		backups = append(backups, backup{currentPath: subtitleFileBackupPath, originalPath: subtitleFilePath})
		langByFile[subtitleFileBackupPath] = lang
		forcedFiles[subtitleFileBackupPath] = forced
		inputFiles = append(inputFiles, subtitleFileBackupPath)
		if forced {
			inputArgs = append(inputArgs, "--language", fmt.Sprintf("0:%s", lang), "--forced-track", "0:1", subtitleFileBackupPath)
		} else {
			inputArgs = append(inputArgs, "--language", fmt.Sprintf("0:%s", lang), subtitleFileBackupPath)
		}
	}

	for _, lang := range slices.Sorted(maps.Keys(subtitles)) {
		for _, sub := range subtitles[lang] {
			addInput(lang, sub.Name, sub.Kind == media.SubtitleKindForced)
		}
	}

	if renameErr != nil {
		return nil, backups, 0, renameErr
	}

	// Video file is passed as last input.
	inputFiles = append(inputFiles, videoFileBackupPath)
	inputArgs = append(inputArgs, videoFileBackupPath)

	// Build per-kind sets of incoming languages so --override-language only replaces
	// the kinds that are actually being supplied (forced replaces forced, full replaces full).
	incomingForcedLangs := map[string]struct{}{}
	incomingFullLangs := map[string]struct{}{}
	for backupPath, lang := range langByFile {
		norm := normalizeLanguage(lang)
		if norm == "" {
			continue
		}
		if forcedFiles[backupPath] {
			incomingForcedLangs[norm] = struct{}{}
		} else {
			incomingFullLangs[norm] = struct{}{}
		}
	}

	// Build track-order by identifying each input and collecting track IDs.
	type identOut struct {
		Tracks []struct {
			Codec      string `json:"codec"`
			ID         int    `json:"id"`
			Type       string
			Properties struct {
				ForcedTrack  bool   `json:"forced_track"`
				Language     string `json:"language,omitempty"`
				LanguageIETF string `json:"language_ietf,omitempty"`
			} `json:"properties"`
		} `json:"tracks"`
	}

	nonSubtitle := []string{}
	subtitleGroups := []*subtitleGroup{{lang: "fre"}, {lang: "eng"}}
	// Collect subtitle track IDs to keep from the video input.
	videoSubtitleTrackIDsToKeep := []string{}
	videoIndex := len(inputFiles) - 1
	removedPGS := 0

	for idx, input := range inputFiles {
		idOpts := []string{"--identification-format", "json", "--identify", input}
		idCmd := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, idOpts...)
		idOutBuf := new(cmdutil.SyncBuffer)
		idErrBuf := new(bytes.Buffer)
		idCmd.Stdout = idOutBuf
		idCmd.Stderr = idErrBuf

		if _, err := cmdutil.MKVToolNixWarnings(ctx, idCmd.Run(), idOutBuf); err != nil {
			return nil, backups, 0, util.ErrorFromStrings(fmt.Errorf("unable to identify input %s: %w", input, err), idOutBuf.String(), idErrBuf.String())
		}

		var id identOut
		if err := json.Unmarshal([]byte(idOutBuf.String()), &id); err != nil {
			return nil, backups, 0, fmt.Errorf("unable to parse MKVMerge identification for %s: %w", input, err)
		}

		for _, t := range id.Tracks {
			entry := fmt.Sprintf("%d:%d", idx, t.ID)
			if t.Type != "subtitles" {
				nonSubtitle = append(nonSubtitle, entry)
				continue
			}

			// Determine the track's language.
			lang := t.Properties.Language
			if lang == "" {
				lang = t.Properties.LanguageIETF
			}
			if lang == "" {
				// Fallback to the language we recorded when renaming files.
				if l, ok := langByFile[input]; ok {
					lang = l
				}
			}
			norm := normalizeLanguage(lang)

			// Drop PGS (bitmap) subtitle tracks from the video input.
			if idx == videoIndex && t.Codec == util.CodecPGS {
				removedPGS++
				continue
			}

			// Drop existing subtitle tracks of the same kind as the incoming ones for matching languages.
			if idx == videoIndex && norm != "" {
				if t.Properties.ForcedTrack {
					if _, ok := incomingForcedLangs[norm]; ok {
						continue
					}
				} else {
					if _, ok := incomingFullLangs[norm]; ok {
						continue
					}
				}
			}

			// Categorize subtitle track by language, separating forced from full.
			if isFrench(norm) {
				norm = "fre"
			} else if isEnglish(norm) {
				norm = "eng"
			}
			groupIndex := slices.IndexFunc(subtitleGroups, func(group *subtitleGroup) bool { return group.lang == norm })
			if groupIndex == -1 {
				groupIndex = len(subtitleGroups)
				subtitleGroups = append(subtitleGroups, &subtitleGroup{lang: norm})
			}
			group := subtitleGroups[groupIndex]
			if t.Properties.ForcedTrack || forcedFiles[input] {
				group.forced = append(group.forced, entry)
			} else {
				group.full = append(group.full, entry)
			}
			if idx == videoIndex {
				videoSubtitleTrackIDsToKeep = append(videoSubtitleTrackIDsToKeep, strconv.Itoa(t.ID))
			}
		}
	}

	// Final desired order: non-subtitle tracks, then subtitle groups by language: French, English, then the others
	// in their original order. Within each language group: forced tracks first, then full.
	finalOrder := slices.Clone(nonSubtitle)
	for _, group := range subtitleGroups {
		finalOrder = append(finalOrder, group.forced...)
		finalOrder = append(finalOrder, group.full...)
	}

	if len(finalOrder) > 0 {
		options = append(options, "--track-order", strings.Join(finalOrder, ","))
	}

	// Limit subtitle tracks for the video input to the ones we kept.
	// This replaces only the incoming subtitle languages while preserving other subtitle tracks.
	{
		videoArg := videoFileBackupPath
		inputArgs = inputArgs[:len(inputArgs)-1]
		if len(videoSubtitleTrackIDsToKeep) == 0 {
			inputArgs = append(inputArgs, "--no-subtitles")
		} else {
			inputArgs = append(inputArgs, "--subtitle-tracks", strings.Join(videoSubtitleTrackIDsToKeep, ","))
		}
		inputArgs = append(inputArgs, videoArg)
	}

	// Finally, append input-specific args (languages and file paths).
	options = append(options, inputArgs...)

	return options, backups, removedPGS, nil
}

func (p *process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

func (p *process) SetOutput(out io.Writer) svc.Runnable {
	p.w = out
	return p
}

// Returns a lowercase language code. If the input is 3+ chars, returns the first 3;
// otherwise returns the input as-is (lowercased). This allows agnostic language matching.
func normalizeLanguage(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if len(l) >= 3 {
		return l[:3]
	}
	return l
}

// Returns true if the normalized language code represents French.
func isFrench(norm string) bool {
	return strings.HasPrefix(norm, "fr")
}

// Returns true if the normalized language code represents English.
func isEnglish(norm string) bool {
	return strings.HasPrefix(norm, "en")
}

package cleaner

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	file           *media.File
	keepOriginal   bool
	useDefaultLang bool
	removedPGS     int
	warnings       []string
	tracker        *progress.Tracker
	w              io.Writer
}

func New(file *media.File, keepOriginal, useDefaultLangRegions bool) svc.Runnable {
	return &process{
		file:           file,
		keepOriginal:   keepOriginal,
		useDefaultLang: useDefaultLangRegions,
		w:              os.Stdout,
	}
}

func (p *process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	if !strings.EqualFold(p.file.Extension(), util.ExtensionMKV) {
		err := p.convertToMKV(ctx)
		if err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to convert file to MKV: %w", err)
		}
	}

	err := p.removePGSTracks(ctx)
	if err != nil {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("failed to remove PGS tracks: %w", err)
	}

	err = p.cleanTracks(ctx)
	if err != nil {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("failed to clean file: %w", err)
	}

	if p.removedPGS > 0 {
		cmdutil.AddTrackerNotice(p.tracker, "removed "+ui.Count(p.removedPGS, "PGS subtitle"))
	}
	for _, warning := range p.warnings {
		cmdutil.AddTrackerNotice(p.tracker, warning)
	}

	p.tracker.MarkAsDone()
	return nil
}

func (p *process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

func (p *process) SetOutput(out io.Writer) svc.Runnable {
	p.w = out
	return p
}

func (p *process) convertToMKV(ctx context.Context) (err error) {
	originalFilePath := p.file.FilePath()
	originalFilePathWithoutExtension := strings.TrimSuffix(
		originalFilePath,
		fmt.Sprintf(".%s", p.file.Extension()),
	)
	newFilePath := fmt.Sprintf("%s.%s", originalFilePathWithoutExtension, util.ExtensionMKV)
	if fsutil.Exists(newFilePath) {
		return fmt.Errorf("%s already exists", newFilePath)
	}

	// Written under a temporary name, so that a failed conversion never leaves an incomplete MKV file behind.
	tmpFilePath := newFilePath + ".tmp"
	defer func() {
		if err != nil {
			_ = os.Remove(tmpFilePath)
		}
	}()

	options := []string{
		"--gui-mode",
		"--output",
		tmpFilePath,
		originalFilePath,
	}

	convert := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	convert.Stdout = bufOut
	convert.Stderr = bufErr

	if err := convert.Start(); err != nil {
		return err
	}

	cmdutil.WatchProgress(p.tracker, bufOut, func(output string) {
		// Tracks remain to be cleaned after the conversion.
		if progress, err := cmdutil.GetMKVMergeProgress(output); err == nil && progress < 100 {
			p.tracker.SetValue(int64(progress))
		}
	})

	warnings, err := cmdutil.MKVToolNixWarnings(ctx, convert.Wait(), bufOut)
	if err != nil {
		return util.ErrorFromStrings(
			fmt.Errorf("failed to convert file to MKV: %w", err),
			bufOut.Messages(),
			bufErr.String(),
		)
	}

	if err := fsutil.SetOwnerAndMode(tmpFilePath, config.UID, config.GID, config.FileMode); err != nil {
		return err
	}
	if err := os.Rename(tmpFilePath, newFilePath); err != nil {
		return fmt.Errorf("failed to rename converted file: %w", err)
	}

	// The converted file may be flawed when there are warnings, so the original is kept.
	p.warnings = append(p.warnings, warnings...)
	if p.keepOriginal || len(warnings) > 0 {
		if err := backUp(originalFilePath); err != nil {
			return err
		}
		if !p.keepOriginal {
			p.warnings = append(p.warnings, "original file kept")
		}
	} else {
		if err := os.Remove(originalFilePath); err != nil {
			return fmt.Errorf("failed to remove original file: %w", err)
		}
	}

	p.file.SetFilePath(newFilePath)

	return nil
}

func backUp(path string) error {
	if err := os.Rename(path, fsutil.BackupPath(path)); err != nil {
		return fmt.Errorf("failed to back up original file: %w", err)
	}
	return nil
}

func (p *process) removePGSTracks(ctx context.Context) (err error) {
	characteristics, err := identify(ctx, p.file.FilePath())
	if err != nil {
		return err
	}

	var pgsIDs []int
	var keepIDs []int

	for _, track := range characteristics.Tracks {
		if track.Type != "subtitles" {
			continue
		}
		if track.Codec == util.CodecPGS {
			pgsIDs = append(pgsIDs, track.ID)
		} else {
			keepIDs = append(keepIDs, track.ID)
		}
	}

	if len(pgsIDs) == 0 {
		return nil
	}

	originalFilePath := p.file.FilePath()
	tmpFilePath := originalFilePath + ".pgs.tmp"
	defer func() {
		if err != nil {
			_ = os.Remove(tmpFilePath)
		}
	}()

	options := []string{
		"--gui-mode",
		"--output",
		tmpFilePath,
	}

	if len(keepIDs) > 0 {
		ids := make([]string, len(keepIDs))
		for i, id := range keepIDs {
			ids[i] = strconv.Itoa(id)
		}
		options = append(options, "--subtitle-tracks", strings.Join(ids, ","))
	} else {
		options = append(options, "--no-subtitles")
	}

	options = append(options, originalFilePath)

	merge := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	merge.Stdout = bufOut
	merge.Stderr = bufErr

	warnings, err := cmdutil.MKVToolNixWarnings(ctx, merge.Run(), bufOut)
	if err != nil {
		return util.ErrorFromStrings(
			fmt.Errorf("failed to remove PGS tracks: %w", err),
			bufOut.Messages(),
			bufErr.String(),
		)
	}

	if err := fsutil.SetOwnerAndMode(tmpFilePath, config.UID, config.GID, config.FileMode); err != nil {
		return err
	}

	// The new file may be flawed when there are warnings, so the original is kept.
	if len(warnings) > 0 {
		if err := backUp(originalFilePath); err != nil {
			return err
		}
		p.warnings = append(p.warnings, warnings...)
		p.warnings = append(p.warnings, "original file kept")
	}

	// Renaming over the original replaces it in one step, so the original is never lost if this fails.
	if err := os.Rename(tmpFilePath, originalFilePath); err != nil {
		return fmt.Errorf("failed to replace file after PGS removal: %w", err)
	}

	p.removedPGS = len(pgsIDs)

	return nil
}

func (p *process) cleanTracks(ctx context.Context) error {
	characteristics, err := identify(ctx, p.file.FilePath())
	if err != nil {
		return err
	}

	options := []string{
		"--edit",
		"info",
		"--set",
		"title=",
		"--tags",
		"all:",
	}

	audioTrackNumber := 1
	subtitleTrackNumber := 1
	videoTrackNumber := 1

	for _, track := range characteristics.Tracks {
		lang := util.ToLanguageRegionalized(
			cmp.Or(track.Properties.LanguageIETF, track.Properties.Language),
			p.useDefaultLang,
		)

		switch track.Type {
		case "audio":
			options = append(options,
				"--edit",
				fmt.Sprintf("track:a%d", audioTrackNumber),
				"--set",
				fmt.Sprintf("language=%s", lang),
				"--set",
				"name=",
			)
			audioTrackNumber++

		case "subtitles":
			isForced := false
			normalizedTrackName := strings.ToLower(track.Properties.TrackName)
			if track.Properties.ForcedTrack || strings.Contains(normalizedTrackName, "forc") {
				isForced = true
			}

			options = append(options,
				"--edit",
				fmt.Sprintf("track:s%d", subtitleTrackNumber),
				"--set",
				fmt.Sprintf("language=%s", lang),
				"--set",
				fmt.Sprintf("name=%s", util.ToLanguageDisplayName(track.Properties.Language, isForced)),
			)
			if isForced {
				options = append(options,
					"--set",
					"flag-default=1",
					"--set",
					"flag-forced=1",
				)
			} else {
				options = append(options,
					"--set",
					"flag-default=0",
					"--set",
					"flag-forced=0",
				)
			}
			subtitleTrackNumber++

		case "video":
			options = append(options,
				"--edit",
				fmt.Sprintf("track:v%d", videoTrackNumber),
				"--set",
				"language=und",
				"--set",
				"name=",
			)
			videoTrackNumber++
		}
	}

	for _, attachment := range characteristics.Attachments {
		options = append(options,
			"--delete-attachment",
			strconv.Itoa(attachment.ID),
		)
	}

	options = append(options, p.file.FilePath())

	propedit := exec.CommandContext(ctx, cmdutil.CommandMKVPropEdit, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	propedit.Stdout = bufOut
	propedit.Stderr = bufErr

	warnings, err := cmdutil.MKVToolNixWarnings(ctx, propedit.Run(), bufOut)
	if err != nil {
		return util.ErrorFromStrings(
			fmt.Errorf("failed to run MKVPropEdit: %w", err),
			bufOut.Messages(),
			bufErr.String(),
		)
	}
	p.warnings = append(p.warnings, warnings...)

	return nil
}

// PGSSubtitle is a track made of images, which is removed when cleaning.
type PGSSubtitle struct {
	Language string
	Title    string
}

// PGSSubtitles lists the subtitles of given video that will be removed.
func PGSSubtitles(ctx context.Context, filePath string) ([]PGSSubtitle, error) {
	characteristics, err := identify(ctx, filePath)
	if err != nil {
		return nil, err
	}
	var subtitles []PGSSubtitle
	for _, track := range characteristics.Tracks {
		if track.Type == "subtitles" && track.Codec == util.CodecPGS {
			subtitles = append(subtitles, PGSSubtitle{Language: track.Properties.Language, Title: track.Properties.TrackName})
		}
	}
	return subtitles, nil
}

// identify retrieves the characteristics of given video.
func identify(ctx context.Context, filePath string) (*mkvmergeIdentificationOutput, error) {
	options := []string{
		"--identification-format",
		"json",
		"--identify",
		filePath,
	}

	merge := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	merge.Stdout = bufOut
	merge.Stderr = bufErr

	_, err := cmdutil.MKVToolNixWarnings(ctx, merge.Run(), bufOut)
	if err != nil {
		return nil, util.ErrorFromStrings(
			fmt.Errorf("unable to retrieve characteristics: %w", err),
			bufOut.Messages(),
			bufErr.String(),
		)
	}

	var characteristics *mkvmergeIdentificationOutput
	err = json.Unmarshal([]byte(bufOut.String()), &characteristics)
	if err != nil {
		return nil, fmt.Errorf("unable to parse characteristics: %w", err)
	}

	return characteristics, nil
}

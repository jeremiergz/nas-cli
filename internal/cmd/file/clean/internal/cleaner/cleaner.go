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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/pterm/pterm"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/media"
	svc "github.com/jeremiergz/nas-cli/internal/service"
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

	if p.file.Extension() != util.ExtensionMKV {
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
		p.tracker.UpdateMessage(strings.TrimRight(p.tracker.Message, " ") +
			fmt.Sprintf(
				" %s removed %d PGS subtitle(s)",
				pterm.FgYellow.Sprint("[!]"),
				p.removedPGS,
			))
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

func (p *process) convertToMKV(ctx context.Context) error {
	originalFilePath := p.file.FilePath()
	originalFilePathWithoutExtension := strings.TrimSuffix(
		originalFilePath,
		fmt.Sprintf(".%s", p.file.Extension()),
	)
	newFilePath := fmt.Sprintf("%s.%s", originalFilePathWithoutExtension, util.ExtensionMKV)

	options := []string{
		"--gui-mode",
		"--output",
		newFilePath,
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

	refreshInterval := cmdutil.RefreshInterval()
	go func() {
		for !p.tracker.IsDone() {
			progress, err := cmdutil.GetMKVMergeProgress(bufOut.String())
			if err == nil {
				if progress == 100 {
					return
				}
				p.tracker.SetValue(int64(progress))
			}
			bufOut.Reset()
			time.Sleep(refreshInterval)
		}
	}()

	if err := convert.Wait(); err != nil {
		return util.ErrorFromStrings(
			fmt.Errorf("failed to convert file to MKV: %w", err),
			bufOut.String(),
			bufErr.String(),
		)
	}

	if err := fsutil.SetOwnerAndMode(newFilePath, config.UID, config.GID, config.FileMode); err != nil {
		return err
	}

	if p.keepOriginal {
		backupFilePath := filepath.Join(
			filepath.Dir(originalFilePath),
			fmt.Sprintf("_%s.bak",
				filepath.Base(originalFilePath),
			),
		)
		if err := os.Rename(originalFilePath, backupFilePath); err != nil {
			return fmt.Errorf("failed to back up original file: %w", err)
		}
	} else {
		if err := os.Remove(originalFilePath); err != nil {
			return fmt.Errorf("failed to remove original file: %w", err)
		}
	}

	p.file.SetFilePath(newFilePath)

	return nil
}

func (p *process) removePGSTracks(ctx context.Context) error {
	characteristics, err := p.getCharacteristics(ctx)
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

	options := []string{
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

	if err := merge.Run(); err != nil {
		_ = os.Remove(tmpFilePath)
		return util.ErrorFromStrings(
			fmt.Errorf("failed to remove PGS tracks: %w", err),
			bufOut.String(),
			bufErr.String(),
		)
	}

	if err := fsutil.SetOwnerAndMode(tmpFilePath, config.UID, config.GID, config.FileMode); err != nil {
		return err
	}

	// Renaming over the original replaces it in one step, so the original is never lost if this fails.
	if err := os.Rename(tmpFilePath, originalFilePath); err != nil {
		return fmt.Errorf("failed to replace file after PGS removal: %w", err)
	}

	p.removedPGS = len(pgsIDs)

	return nil
}

func (p *process) cleanTracks(ctx context.Context) error {
	characteristics, err := p.getCharacteristics(ctx)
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

	err = propedit.Run()
	if err != nil {
		return util.ErrorFromStrings(
			fmt.Errorf("failed to run MKVPropEdit: %w", err),
			bufOut.String(),
			bufErr.String(),
		)
	}

	return nil
}

// Retrieves the characteristics of given MKV file.
func (p *process) getCharacteristics(ctx context.Context) (*mkvmergeIdentificationOutput, error) {
	options := []string{
		"--identification-format",
		"json",
		"--identify",
		p.file.FilePath(),
	}

	merge := exec.CommandContext(ctx, cmdutil.CommandMKVMerge, options...)

	bufOut := new(cmdutil.SyncBuffer)
	bufErr := new(bytes.Buffer)
	merge.Stdout = bufOut
	merge.Stderr = bufErr

	err := merge.Run()
	if err != nil {
		return nil, util.ErrorFromStrings(
			fmt.Errorf("unable to retrieve characteristics: %w", err),
			bufOut.String(),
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

package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"

	"github.com/jeremiergz/nas-cli/internal/cmd/subtitle/sync/internal/aligner"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

type referenceKind string

const (
	referenceKindAudio        referenceKind = "audio"
	referenceKindSubtitle     referenceKind = "sub"
	referenceKindSubtitleFile referenceKind = "file"
	// A subtitle file that is synchronized before the ones matched against it.
	referenceKindSynchronizedFile referenceKind = "synchronized"
)

// reference is something to match subtitles against.
type reference struct {
	kind referenceKind
	// ISO 639-2 code, or empty if unknown.
	language string
	stream   int
	// Only set for subtitle files.
	file  string
	label string

	isDefault  bool
	isForced   bool
	isOriginal bool
	// Whether a subtitle file is known to be on time, or will be once synchronized.
	isOnTime bool
}

type videoInfo struct {
	duration   time.Duration
	references []reference
}

type probedVideo struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []probedStream `json:"streams"`
}

type probedStream struct {
	Index         int               `json:"index"`
	ChannelLayout string            `json:"channel_layout"`
	CodecName     string            `json:"codec_name"`
	CodecType     string            `json:"codec_type"`
	Tags          map[string]string `json:"tags"`
	Disposition   struct {
		Default  int `json:"default"`
		Forced   int `json:"forced"`
		Original int `json:"original"`
	} `json:"disposition"`
}

// Other subtitle codecs are made of images.
var textSubtitleCodecs = []string{"ass", "mov_text", "ssa", "subrip", "text", "webvtt"}

func probeVideo(ctx context.Context, videoPath string, anyLanguage bool) (videoInfo, error) {
	args := []string{
		"-v", "error",
		"-show_entries", "format=duration" +
			":stream=index,codec_type,codec_name,channel_layout" +
			":stream_disposition=default,original,forced" +
			":stream_tags=language,LANGUAGE,language_ietf,title",
		"-of", "json",
		videoPath,
	}
	output, err := exec.CommandContext(ctx, cmdutil.CommandFFprobe, args...).Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			err = util.ErrorFromStrings(err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return videoInfo{}, fmt.Errorf("ffprobe failed on %s: %w", videoPath, err)
	}

	var probed probedVideo
	if err := json.Unmarshal(output, &probed); err != nil {
		return videoInfo{}, fmt.Errorf("failed to parse ffprobe output: %w", err)
	}

	info := videoInfo{references: streamReferences(probed.Streams, anyLanguage)}
	// It may be missing, which only matters for audio.
	if duration, err := strconv.ParseFloat(probed.Format.Duration, 64); err == nil {
		info.duration = time.Duration(duration * float64(time.Second))
	}
	return info, nil
}

// streamReferences returns audio and text subtitles. Unless anyLanguage is true, those in an unsupported language
// are left out.
func streamReferences(streams []probedStream, anyLanguage bool) []reference {
	var references []reference
	counts := map[string]int{}
	for _, stream := range streams {
		counts[stream.CodecType]++

		var kind referenceKind
		var icon ui.Icon
		var name string
		switch {
		case stream.CodecType == "audio":
			kind, icon, name = referenceKindAudio, ui.IconAudio, "Audio"
		case stream.CodecType == "subtitle" && slices.Contains(textSubtitleCodecs, stream.CodecName):
			kind, icon, name = referenceKindSubtitle, ui.IconSubtitle, "Subtitles"
		default:
			continue
		}
		lang := streamLanguage(stream)
		if !anyLanguage && lang != "" && !isSupportedLanguage(lang) {
			continue
		}

		details := []string{strings.TrimSpace(stream.CodecName + " " + stream.ChannelLayout)}
		title := streamTag(stream, "title")
		if title != "" {
			details = append(details, title)
		}
		if stream.Disposition.Original != 0 {
			details = append(details, "original")
		}
		if stream.Disposition.Default != 0 {
			details = append(details, "default")
		}
		if stream.Disposition.Forced != 0 {
			details = append(details, "forced")
		}

		references = append(references, reference{
			kind:       kind,
			language:   lang,
			stream:     stream.Index,
			label:      referenceLabel(icon, fmt.Sprintf("%s #%d", name, counts[stream.CodecType]), lang, details...),
			isDefault:  stream.Disposition.Default != 0,
			isForced:   stream.Disposition.Forced != 0 || isForcedTitle(title),
			isOriginal: stream.Disposition.Original != 0,
		})
	}
	return references
}

// isForcedTitle recognizes titles such as "Forced" and "Français (forcés)", as many videos have no other indication.
func isForcedTitle(title string) bool {
	return strings.Contains(util.RemoveDiacritics(strings.ToLower(title)), "force")
}

// filterReferences ignores empty criteria.
func filterReferences(references []reference, kind referenceKind, language string) []reference {
	return slices.DeleteFunc(slices.Clone(references), func(r reference) bool {
		isKind := kind == "" || r.kind == kind || (kind == referenceKindSubtitle && r.kind != referenceKindAudio)
		return !isKind || (language != "" && r.language != language)
	})
}

// defaultReference prefers full subtitles in the same language for forced ones, as these have too few words to be matched
// reliably against speech. Otherwise, it prefers English audio, then French audio. If nothing is suitable, ok is false.
func defaultReference(job syncJob, references []reference) (r reference, ok bool) {
	var preferences []func(r reference) bool
	if job.forced {
		preferences = append(preferences,
			func(r reference) bool { return r.isOnTime && r.language == job.language },
			func(r reference) bool {
				return r.kind == referenceKindSubtitle && !r.isForced && r.language == job.language
			},
		)
	}
	for _, isLanguage := range []func(r reference) bool{
		func(r reference) bool { return r.language == aligner.English },
		func(r reference) bool { return r.language == aligner.French },
		func(reference) bool { return true },
	} {
		isAudio := func(r reference) bool { return r.kind == referenceKindAudio && isLanguage(r) }
		preferences = append(preferences,
			func(r reference) bool { return isAudio(r) && r.isOriginal },
			func(r reference) bool { return isAudio(r) && r.isDefault },
			isAudio,
		)
	}
	// Only the user knows whether other subtitle files are on time.
	preferences = append(preferences, func(r reference) bool { return r.kind == referenceKindSubtitle })

	for _, isPreferred := range preferences {
		if i := slices.IndexFunc(references, isPreferred); i >= 0 {
			return references[i], true
		}
	}
	return reference{}, false
}

func isSupportedLanguage(language string) bool {
	return language == aligner.English || language == aligner.French
}

func displayLanguage(language string) string {
	if name := util.ToLanguageDisplayName(language, false); name != "" {
		return name
	}
	return "Unknown"
}

// referenceLabel aligns the name, the language and the details of references.
func referenceLabel(icon ui.Icon, name, language string, details ...string) string {
	const (
		// Enough for "Subtitles #99".
		nameWidth = 13
		// Enough for "Japanese".
		languageWidth = 8
	)
	return icon.Label(fmt.Sprintf("%s  %s %s  %s",
		ui.Pad(name, nameWidth),
		ui.Flag(language),
		ui.Pad(displayLanguage(language), languageWidth),
		ui.Details(details...),
	))
}

// normalizeLanguage returns the code used in filenames, e.g. "fre" for "fr", "fra" or "fr-CA".
func normalizeLanguage(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == aligner.French {
		// The language package only knows "fra".
		return code
	}
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	base, confidence := tag.Base()
	if confidence != language.Exact {
		// The package guesses English for undetermined languages.
		return code
	}
	switch base.ISO3() {
	case "eng":
		return aligner.English
	case "fra":
		return aligner.French
	default:
		return code
	}
}

// streamLanguage returns an empty string if the language is unknown.
func streamLanguage(stream probedStream) string {
	for _, key := range []string{"language", "language_ietf"} {
		if language := normalizeLanguage(streamTag(stream, key)); language != "" && language != "und" {
			return language
		}
	}
	return ""
}

func streamTag(stream probedStream, key string) string {
	for tag, value := range stream.Tags {
		if strings.EqualFold(tag, key) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

package uploader

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/spf13/viper"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/image"
	"github.com/jeremiergz/nas-cli/internal/media"
	svc "github.com/jeremiergz/nas-cli/internal/service"
	"github.com/jeremiergz/nas-cli/internal/util"
	"github.com/jeremiergz/nas-cli/internal/util/cmdutil"
)

var (
	_ svc.Runnable = (*process)(nil)
)

type process struct {
	destination      string
	file             media.MediaFile
	imageFiles       []*image.Image
	keepOriginal     bool
	kind             media.Kind
	ownerUID         int
	ownerGID         int
	permissionsDepth uint
	remoteHost       string
	tracker          *progress.Tracker
	w                io.Writer
}

func New(
	kind media.Kind,
	file media.MediaFile,
	imageFiles []*image.Image,
	destDir string,
	keepOriginal bool,
	permissionsDepth uint,
) svc.Runnable {
	return &process{
		destination:      destDir,
		file:             file,
		imageFiles:       imageFiles,
		keepOriginal:     keepOriginal,
		kind:             kind,
		ownerUID:         viper.GetInt(config.KeySCPChownUID),
		ownerGID:         viper.GetInt(config.KeySCPChownGID),
		permissionsDepth: permissionsDepth,
		remoteHost:       viper.GetString(config.KeySSHHost),
		w:                os.Stdout,
	}
}

func (p *process) Run(ctx context.Context) error {
	if p.tracker == nil {
		return fmt.Errorf("required tracker is not set")
	}

	p.tracker.Start()

	remoteParentDir := filepath.Dir(p.destination)

	err := svc.SFTP.Client.MkdirAll(remoteParentDir)
	if err != nil {
		p.tracker.MarkAsErrored()
		return fmt.Errorf("failed to create remote directory: %w", err)
	}
	p.tracker.SetValue(1)

	rsync := newRsyncCommand(ctx, p.file.FilePath(), p.remoteHost, remoteParentDir)

	bufOut := &cmdutil.SyncBuffer{}
	bufErr := new(bytes.Buffer)
	rsync.Stdout = bufOut
	rsync.Stderr = bufErr

	if err := rsync.Start(); err != nil {
		p.tracker.MarkAsErrored()
		return err
	}

	cmdutil.WatchProgress(p.tracker, bufOut, func(output string) {
		// Keep the progress under 99 because the last 1% is for changing permissions.
		if progress, err := getRsyncProgress(output); err == nil && progress > 1 && progress <= 99 {
			p.tracker.SetValue(int64(progress))
		}
	})

	if err := rsync.Wait(); err != nil {
		p.tracker.MarkAsErrored()
		return util.ErrorFromStrings(
			fmt.Errorf("failed to run Rsync: %w", err),
			bufOut.Messages(),
			bufErr.String(),
		)
	}

	entriesToChangePermsFor := map[string]fs.FileMode{}

	// Add permissions for each parent directory depending on given depth.
	currentRemoteParentDir := remoteParentDir
	for i := uint(0); i < p.permissionsDepth; i++ {
		entriesToChangePermsFor[currentRemoteParentDir] = config.DirectoryMode
		currentRemoteParentDir = filepath.Dir(currentRemoteParentDir)
	}
	entriesToChangePermsFor[p.destination] = config.FileMode

	for _, imageFile := range p.imageFiles {
		imageDestFileName := imageFile.Name + filepath.Ext(imageFile.FilePath)

		// NOTE: Not sure this is easily understandable, but if the image file has a subdirectory
		// in its name, we need to create that subdirectory in the remote destination and change
		// permissions for it as well.
		if strings.Contains(imageFile.Name, "/") {
			dir := filepath.Dir(imageFile.Name)
			additionalDir := filepath.Join(filepath.Dir(remoteParentDir), dir)
			entriesToChangePermsFor[additionalDir] = config.DirectoryMode
		}

		var imageDestDir string
		switch p.kind {
		case media.KindMovie:
			imageDestDir = remoteParentDir
		case media.KindTVShow, media.KindAnime:
			imageDestDir = filepath.Dir(remoteParentDir)
		}

		imageDestFilePath := filepath.Join(imageDestDir, imageDestFileName)

		err := p.uploadImageFile(ctx, imageFile.FilePath, imageDestFilePath)
		if err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to upload %s image file: %w", imageFile.Name, err)
		}

		entriesToChangePermsFor[imageDestFilePath] = config.FileMode
	}

	eg := cmdutil.NewGroup(0)

	for entry, chmod := range entriesToChangePermsFor {
		eg.Go(func() error {
			err := svc.SFTP.Client.Chmod(entry, chmod)
			if err != nil {
				return err
			}
			return nil
		})
		eg.Go(func() error {
			err := svc.SFTP.Client.Chown(entry, p.ownerUID, p.ownerGID)
			if err != nil {
				return err
			}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		p.tracker.MarkAsErrored()
		return err
	}

	if !p.keepOriginal {
		for _, imageFile := range p.imageFiles {
			if err := os.Remove(imageFile.FilePath); err != nil {
				p.tracker.MarkAsErrored()
				return fmt.Errorf("failed to remove local image file: %w", err)
			}
		}
		if err := os.Remove(p.file.FilePath()); err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to remove local file: %w", err)
		}
	}

	p.tracker.MarkAsDone()
	return nil
}

// newRsyncCommand returns the command that uploads a file to a directory of the remote host. An interrupted upload is
// resumed, since --inplace leaves the partial file and Rsync only sends what differs from it. This must not be done with
// --append, which does not compare contents: it would add the end of the file to another version of it.
func newRsyncCommand(ctx context.Context, filePath, remoteHost, remoteDir string) *exec.Cmd {
	options := []string{
		"--inplace",
		"--no-perms",
		"--no-times",
		"--progress",
		filePath,
		fmt.Sprintf("%s:%q", remoteHost, remoteDir),
	}

	rsync := exec.CommandContext(ctx, cmdutil.CommandRsync, options...)
	// Since 3.2.4, Rsync escapes remote paths itself, which makes the quotes part of the path. The one shipped with macOS
	// does not and needs them, so ask for the old behavior. It is set as a variable since macOS rejects the option.
	rsync.Env = append(rsync.Environ(), "RSYNC_OLD_ARGS=1")

	return rsync
}

func (p *process) uploadImageFile(_ context.Context, imageFilePath, targetFilePath string) error {
	remoteDir := filepath.Dir(targetFilePath)
	if remoteDir != "." {
		err := svc.SFTP.Client.MkdirAll(remoteDir)
		if err != nil {
			p.tracker.MarkAsErrored()
			return fmt.Errorf("failed to create remote directory: %w", err)
		}
	}

	src, err := os.Open(imageFilePath)
	if err != nil {
		return fmt.Errorf("failed to open image file: %w", err)
	}
	defer func() { _ = src.Close() }()

	dst, err := svc.SFTP.Client.OpenFile(targetFilePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("failed to open remote file: %w", err)
	}
	_, copyErr := io.Copy(dst, src)
	// Closing flushes the remote file, so its error is the one that reports a failed write.
	closeErr := dst.Close()
	if copyErr != nil {
		return fmt.Errorf("failed to upload image file: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("failed to finish uploading image file: %w", closeErr)
	}

	return nil
}

func (p *process) SetOutput(w io.Writer) svc.Runnable {
	p.w = w
	return p
}

func (p *process) SetTracker(tracker *progress.Tracker) svc.Runnable {
	p.tracker = tracker
	return p
}

var rsyncProgressRegexp = regexp.MustCompile(`(?m)(?:\s+)(?P<Percentage>\d+)(?:%)(?:\s+)`)

func getRsyncProgress(str string) (percentage int, err error) {
	allProgressMatches := rsyncProgressRegexp.FindAllStringSubmatch(str, -1)
	if len(allProgressMatches) == 0 {
		return 0, fmt.Errorf("could not find progress percentage")
	}

	progressMatches := allProgressMatches[len(allProgressMatches)-1]

	if len(progressMatches) != 2 {
		return 0, fmt.Errorf("could not find progress percentage")
	}

	percentageIndex := rsyncProgressRegexp.SubexpIndex("Percentage")
	if percentageIndex == -1 {
		return 0, fmt.Errorf("could not determine progress percentage")
	}
	percentage, err = strconv.Atoi(progressMatches[percentageIndex])
	if err != nil {
		return 0, fmt.Errorf("could not parse progress percentage: %w", err)
	}

	return percentage, nil
}

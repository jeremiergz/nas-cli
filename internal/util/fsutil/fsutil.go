package fsutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jeremiergz/nas-cli/internal/config"
)

// Verifies that given path exists and sets "config.WD" variable.
func InitializeWorkingDir(path string) error {
	config.WD, _ = filepath.Abs(path)
	stats, err := os.Stat(config.WD)
	if err != nil || !stats.IsDir() {
		return fmt.Errorf("%s is not a valid directory", config.WD)
	}

	return nil
}

// List returns the files under wd whose extension is in extensions and whose name does not match regExp.
// Paths are relative to wd. Subdirectories are only visited when recursive is true.
// Any directory that cannot be read is reported as an error instead of being skipped silently.
func List(wd string, extensions []string, regExp *regexp.Regexp, recursive bool) ([]string, error) {
	fileList := []string{}
	err := filepath.WalkDir(wd, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == wd {
			return nil
		}
		if entry.IsDir() {
			if !recursive {
				return filepath.SkipDir
			}
			return nil
		}

		ext := strings.TrimPrefix(filepath.Ext(entry.Name()), ".")
		if !slices.Contains(extensions, ext) {
			return nil
		}
		if regExp != nil && regExp.MatchString(entry.Name()) {
			return nil
		}

		relPath, err := filepath.Rel(wd, path)
		if err != nil {
			return err
		}
		fileList = append(fileList, relPath)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list files in %s: %w", wd, err)
	}

	return fileList, nil
}

// SetOwnerAndMode changes the owner of path to uid and gid, then sets its permissions to mode.
func SetOwnerAndMode(path string, uid, gid int, mode fs.FileMode) error {
	if err := os.Chown(path, uid, gid); err != nil {
		return fmt.Errorf("could not set owner of %s: %w", path, err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("could not set permissions of %s: %w", path, err)
	}
	return nil
}

// BackupPath returns where to keep the original of a file that is about to be replaced: "_<name>.bak" in the same
// directory, or "_<name>.2.bak" and so on if that is taken, so that the first original is never lost.
func BackupPath(path string) string {
	dir, name := filepath.Split(path)
	backupPath := filepath.Join(dir, fmt.Sprintf("_%s.bak", name))
	for i := 2; Exists(backupPath); i++ {
		backupPath = filepath.Join(dir, fmt.Sprintf("_%s.%d.bak", name, i))
	}
	return backupPath
}

// Exists reports whether there is anything at path, even a broken link.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Replace moves newPath to path. If there is already a file at path, it is kept as a backup.
func Replace(path, newPath string) error {
	backupPath := BackupPath(path)
	backupErr := os.Rename(path, backupPath)
	if backupErr != nil && !errors.Is(backupErr, os.ErrNotExist) {
		return fmt.Errorf("failed to back up %s: %w", path, backupErr)
	}
	if err := os.Rename(newPath, path); err != nil {
		err = fmt.Errorf("failed to save %s: %w", path, err)
		if backupErr == nil {
			err = errors.Join(err, Restore(path, backupPath))
		}
		return err
	}
	return nil
}

// Restore moves a backup back to path. Its error is a [RestoreError].
func Restore(path, backupPath string) error {
	if err := os.Rename(backupPath, path); err != nil {
		return &RestoreError{fmt.Errorf("failed to restore %s: %w", path, err)}
	}
	return nil
}

// RestoreError tells that a file is still under the name of its backup. It matters even when what led to it does not,
// such as an interruption.
type RestoreError struct{ error }

func (e *RestoreError) Unwrap() error { return e.error }

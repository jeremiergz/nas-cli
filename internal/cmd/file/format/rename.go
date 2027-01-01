package format

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jeremiergz/nas-cli/internal/config"
	"github.com/jeremiergz/nas-cli/internal/ui"
	"github.com/jeremiergz/nas-cli/internal/util/fsutil"
)

// renaming holds the current and the new name of a file.
type renaming struct {
	from, to string
}

// rename renames the files of a directory, or none of them if that would overwrite a file.
func rename(wd string, renamings []renaming, owner, group int) error {
	if err := checkRenamings(wd, renamings); err != nil {
		return err
	}

	for _, r := range renamings {
		newPath := filepath.Join(wd, r.to)
		if err := os.Rename(filepath.Join(wd, r.from), newPath); err != nil {
			return fmt.Errorf("could not rename %s to %s: %w", r.from, r.to, err)
		}
		if err := fsutil.SetOwnerAndMode(newPath, owner, group, config.FileMode); err != nil {
			return err
		}
		ui.PrintSuccess("%s", r.to)
	}
	return nil
}

// checkRenamings returns an error for each file that would overwrite another one.
func checkRenamings(wd string, renamings []renaming) error {
	var errs []error
	sources := map[string]string{}
	for _, r := range renamings {
		// Names that only differ by their case are the same file on some systems.
		key := strings.ToLower(r.to)
		if other, ok := sources[key]; ok {
			errs = append(errs, fmt.Errorf("%s and %s would have the same name: %s", other, r.from, r.to))
			continue
		}
		sources[key] = r.from

		existing, err := os.Lstat(filepath.Join(wd, r.to))
		if err != nil {
			continue
		}
		current, err := os.Lstat(filepath.Join(wd, r.from))
		if err != nil || !os.SameFile(existing, current) {
			errs = append(errs, fmt.Errorf("%s cannot be renamed: %s already exists", r.from, r.to))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("no file was renamed\n%w", errors.Join(errs...))
	}
	return nil
}

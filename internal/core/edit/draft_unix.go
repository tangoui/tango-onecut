//go:build !windows

package edit

import (
	"errors"
	"os"
)

func replaceDraft(from, to string) error { return os.Rename(from, to) }

func syncDraftDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

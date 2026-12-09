//go:build cgo && (darwin || windows || (linux && !android))

package storage

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/tangoui/tango/service/paths"

	"onecut/internal/core/apptext"
)

const legacyAppID = "local.yijian.dev"

func PrepareLanguage(appID string) (string, string) {
	config, err := paths.Config(appID)
	choice, path := apptext.System, ""
	if err == nil {
		path = filepath.Join(config, "language")
		choice, err = apptext.ReadPreference(path)
	}
	if err != nil {
		log.Print(err)
	}
	if err := apptext.Use(choice); err != nil {
		log.Print(err)
	}
	return path, choice
}

func PrepareDraftStorage(appID string) string {
	current, err := paths.For(appID)
	if err != nil {
		log.Print(err)
		return ""
	}
	legacy, err := paths.For(legacyAppID)
	if err != nil {
		log.Print(err)
	} else {
		// Older builds wrote the recent list and dropped drafts to Config.
		sources := []string{legacy.Data}
		if legacy.Config != legacy.Data {
			sources = append(sources, legacy.Config)
		}
		if err := migrateDirectory(current.Data, sources...); err != nil {
			log.Printf(apptext.Text("迁移 OneCut 数据：%v"), err)
		}
		if err := migrateDirectory(current.Cache, legacy.Cache); err != nil {
			log.Printf(apptext.Text("迁移 OneCut 缓存：%v"), err)
		}
	}
	return filepath.Join(current.Data, "recent-drafts.json")
}

func migrateDirectory(dst string, sources ...string) error {
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var stage string
	for _, src := range sources {
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if stage == "" {
			parent := filepath.Dir(dst)
			if err := os.MkdirAll(parent, 0700); err != nil {
				return err
			}
			var err error
			stage, err = os.MkdirTemp(parent, ".onecut-migrate-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(stage)
		}
		if err := copyStorageTree(stage, src); err != nil {
			return err
		}
	}
	if stage == "" {
		return nil
	}
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(stage, dst)
}

func copyStorageTree(dst, src string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info, err := os.Lstat(target); err == nil {
			if entry.IsDir() && !info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		switch {
		case entry.IsDir():
			return os.Mkdir(target, 0700)
		case entry.Type().IsRegular():
			return copyStorageFile(target, path)
		default:
			return nil
		}
	})
}

func copyStorageFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

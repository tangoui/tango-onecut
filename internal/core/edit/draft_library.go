package edit

import (
	"errors"

	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"onecut/internal/core/apptext"
)

var draftLibraryMu sync.Mutex

const (
	DraftExtension       = ".onecut"
	LegacyDraftExtension = ".yijian"
	DefaultDraftFilename = "未命名" + DraftExtension
)

func IsDraftPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == DraftExtension || ext == LegacyDraftExtension
}

func RenameDraft(path, name string) error {
	draftLibraryMu.Lock()
	defer draftLibraryMu.Unlock()
	p, _, err := Load(path)
	if err != nil {
		return err
	}
	if name, err = draftName(name); err != nil {
		return err
	}
	if p.Name == name {
		return nil
	}
	p.Name = name
	return Save(path, p)
}

func CopyDraft(from, to, name string) error {
	draftLibraryMu.Lock()
	defer draftLibraryMu.Unlock()
	p, _, err := Load(from)
	if err != nil {
		return err
	}
	if p.Name, err = draftName(name); err != nil {
		return err
	}
	if _, err := os.Lstat(to + ".bak"); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = os.ErrExist
		}
		return err
	}
	return Create(to, p)
}

func draftName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 120 || strings.ContainsAny(name, "\x00\r\n") {
		return "", apptext.Error("请输入 1–120 个字符的草稿名称")
	}
	return name, nil
}

func trashedDraftPath(path string) string {
	return filepath.Join(filepath.Dir(path), ".onecut-trash", filepath.Base(path), "draft"+DraftExtension)
}

// Use an existing archive for lookup and interrupted operations. New archives
// go into the OneCut directory regardless of the original file extension.
func locateDraftArchive(path string) (string, error) {
	stored := trashedDraftPath(path)
	if _, err := os.Lstat(filepath.Dir(stored)); !errors.Is(err, os.ErrNotExist) {
		return stored, err
	}
	legacy := filepath.Join(filepath.Dir(path), ".yijian-trash", filepath.Base(path), "draft"+LegacyDraftExtension)
	if _, err := os.Lstat(filepath.Dir(legacy)); !errors.Is(err, os.ErrNotExist) {
		return legacy, err
	}
	return stored, os.ErrNotExist
}

func LoadTrashedDraft(path string) (Project, os.FileInfo, error) {
	stored, err := locateDraftArchive(path)
	if err != nil {
		return Project{}, nil, err
	}
	return loadDraftArchive(path, stored)
}

func loadDraftArchive(path, stored string) (Project, os.FileInfo, error) {
	for _, name := range []string{stored, stored + ".bak"} {
		info, err := regularDraft(name)
		if err != nil {
			continue
		}
		p, _, err := parseDraftAt(name, filepath.Dir(path))
		if err == nil {
			return p, info, nil
		}
	}
	return Project{}, nil, apptext.Errorf("无法读取回收站草稿 %s: %w", path, os.ErrNotExist)
}

func regularDraft(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		err = apptext.Errorf("草稿必须是普通文件：%s", path)
	}
	return info, err
}

func TrashDraft(path string) error {
	draftLibraryMu.Lock()
	defer draftLibraryMu.Unlock()
	stored, err := locateDraftArchive(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, _, err := Load(path); err != nil {
			return err
		}
		if err := archiveDraft(path, stored); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	suffixes := []string{"", ".bak"}
	for _, suffix := range suffixes {
		if _, err := matchDraftEntry(path+suffix, stored+suffix); err != nil {
			return err
		}
	}
	for _, suffix := range suffixes {
		exists, err := matchDraftEntry(path+suffix, stored+suffix)
		if err != nil {
			return err
		}
		if exists {
			if err := os.Remove(path + suffix); err != nil {
				return err
			}
		}
	}
	return syncDraftDirectory(filepath.Dir(path))
}

func archiveDraft(path, stored string) error {
	bundle := filepath.Dir(stored)
	parent := filepath.Dir(bundle)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".pending-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, suffix := range []string{"", ".bak"} {
		if _, err := regularDraft(path + suffix); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.Link(path+suffix, filepath.Join(stage, filepath.Base(stored)+suffix)); err != nil {
			return err
		}
	}
	if err := syncDraftDirectory(stage); err != nil {
		return err
	}
	if err := os.Rename(stage, bundle); err != nil {
		return err
	}
	return errors.Join(syncDraftDirectory(parent), syncDraftDirectory(filepath.Dir(parent)))
}

// A path created by an interrupted operation can be reused only when it
// still points at the archived file. Leave new files entirely untouched.
func matchDraftEntry(active, stored string) (bool, error) {
	a, err := regularDraft(active)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s, err := regularDraft(stored)
	if err == nil && os.SameFile(a, s) {
		return true, nil
	}
	return false, apptext.Errorf("草稿位置已被占用 %s: %w", active, os.ErrExist)
}

func RestoreDraft(path string) error {
	draftLibraryMu.Lock()
	defer draftLibraryMu.Unlock()
	stored, err := locateDraftArchive(path)
	if err != nil {
		return err
	}
	if _, _, err := loadDraftArchive(path, stored); err != nil {
		return err
	}
	for _, suffix := range []string{"", ".bak"} {
		if _, err := matchDraftEntry(path+suffix, stored+suffix); err != nil {
			return err
		}
	}
	for _, suffix := range []string{".bak", ""} {
		if _, err := regularDraft(stored + suffix); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if exists, err := matchDraftEntry(path+suffix, stored+suffix); err != nil {
			return err
		} else if !exists {
			if err := os.Link(stored+suffix, path+suffix); err != nil {
				return err
			}
		}
	}
	if err := syncDraftDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	return removeDraftArchive(filepath.Dir(stored))
}

func PurgeDraft(path string) error {
	draftLibraryMu.Lock()
	defer draftLibraryMu.Unlock()
	stored, err := locateDraftArchive(path)
	if err != nil {
		return err
	}
	return removeDraftArchive(filepath.Dir(stored))
}

func removeDraftArchive(bundle string) error {
	parent := filepath.Dir(bundle)
	discard, err := os.MkdirTemp(parent, ".deleted-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(discard)
	if err := os.Rename(bundle, filepath.Join(discard, "draft")); err != nil {
		return err
	}
	return syncDraftDirectory(parent)
}

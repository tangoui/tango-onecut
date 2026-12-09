package edit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDraftLibraryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "原草稿.yijian")
	media := filepath.Join(dir, "素材.mov")
	h := NewHistory(New("原草稿"))
	if err := h.Import(media, 30); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	if err := RenameDraft(path, "重新命名"); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "中文副本.yijian")
	if err := CopyDraft(path, other, "重新命名 副本"); err != nil {
		t.Fatal(err)
	}
	duplicate, _, err := Load(other)
	if err != nil || duplicate.Name != "重新命名 副本" || duplicate.Assets[0].Path != media {
		t.Fatalf("copy = %+v, %v", duplicate, err)
	}
	if err := CopyDraft(path, other, "overwrite"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("copy collision: %v", err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".onecut-trash", filepath.Base(path), "draft.onecut")); err != nil {
		t.Fatal(err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original still open: %v", err)
	}
	p, _, err := LoadTrashedDraft(path)
	if err != nil || p.Name != "重新命名" {
		t.Fatalf("trash = %q, %v", p.Name, err)
	}
	if err := Create(path, New("新草稿")); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDraft(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("restore collision: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDraft(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, recovered, err := Load(path); err != nil || !recovered || p.Name != "原草稿" {
		t.Fatalf("backup = %q, %v, %v", p.Name, recovered, err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	if err := PurgeDraft(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadTrashedDraft(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trash still exists: %v", err)
	}
}

func TestLegacyTrash(t *testing.T) {
	for _, purge := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "旧草稿.yijian")
		bundle := filepath.Join(filepath.Dir(path), ".yijian-trash", filepath.Base(path))
		if err := os.MkdirAll(bundle, 0700); err != nil {
			t.Fatal(err)
		}
		stored := filepath.Join(bundle, "draft.yijian")
		if err := Create(stored, New("旧草稿")); err != nil {
			t.Fatal(err)
		}
		if p, _, err := LoadTrashedDraft(path); err != nil || p.Name != "旧草稿" {
			t.Fatalf("legacy trash = %q, %v", p.Name, err)
		}
		if purge {
			if err := PurgeDraft(path); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := RestoreDraft(path); err != nil {
				t.Fatal(err)
			}
			if p, _, err := Load(path); err != nil || p.Name != "旧草稿" {
				t.Fatalf("restored = %q, %v", p.Name, err)
			}
		}
		if _, err := os.Stat(bundle); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("legacy archive cleanup: %v", err)
		}
	}
}

func TestInterruptedTrashAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "中断.yijian")
	if err := Create(path, New("首版")); err != nil {
		t.Fatal(err)
	}
	if err := RenameDraft(path, "次版"); err != nil {
		t.Fatal(err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	stored := trashedDraftPath(path)
	if err := os.Link(stored+".bak", path+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDraft(path); err != nil {
		t.Fatal(err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(stored, path); err != nil {
		t.Fatal(err)
	}
	if err := TrashDraft(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("draft still active: %v", err)
	}
}

package edit

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCutDeleteAndHistory(t *testing.T) {
	p := New("test")
	h := NewHistory(p)
	if err := h.Import("source.mov", 270); err != nil {
		t.Fatal(err)
	}
	if h.Split(0) || h.Split(270) || !h.Split(60) || !h.Split(120) || !h.Delete(1) {
		t.Fatal("wrong split or delete result")
	}
	if got := h.Project(); got.Length() != 210 || !slices.Equal(got.Clips, []Clip{{0, 60}, {120, 270}}) {
		t.Fatalf("ripple delete: %+v", got)
	}
	for _, pair := range [][2]int{{0, 0}, {59, 59}, {60, 120}, {209, 269}} {
		if got, ok := h.Project().SourceFrame(pair[0]); !ok || got != pair[1] {
			t.Fatalf("frame %d maps to %d, want %d", pair[0], got, pair[1])
		}
	}
	if _, ok := h.Project().SourceFrame(210); ok {
		t.Fatal("end of the track must be exclusive")
	}
	if !h.Undo() || h.Project().Length() != 270 || !h.Redo() || h.Project().Length() != 210 || !h.Undo() {
		t.Fatal("undo/redo history")
	}
	if !h.Delete(0) || h.Redo() {
		t.Fatal("a new edit must invalidate redo")
	}
}

func TestSaveReopenAndRecover(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.yijian")
	p := New("rough edit")
	h := NewHistory(p)
	if err := h.Import(filepath.Join(dir, "video.mp4"), 180); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	h.Split(75)
	h.Delete(0)
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	opened, recovered, err := Load(path)
	if err != nil || recovered || opened.Length() != 105 || opened.Source != h.Project().Source {
		t.Fatalf("reopen: %+v, recovered=%v, err=%v", opened, recovered, err)
	}
	if err := opened.CheckSource(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	older, recovered, err := Load(path)
	if err != nil || !recovered || older.Length() != 180 {
		t.Fatalf("recover: %+v, recovered=%v, err=%v", older, recovered, err)
	}
	if err := Save(path, older); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, recovered, err := Load(path); err != nil || !recovered || p.Length() != 180 {
		t.Fatalf("valid backup must survive a corrupt canonical file: %+v, %v, %v", p, recovered, err)
	}
}

func TestCreatePreservesExistingDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.yijian")
	if err := Create(path, New("original")); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, New("replacement")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwriting draft: %v", err)
	}
	p, _, err := Load(path)
	if err != nil || p.Name != "original" {
		t.Fatalf("original draft changed: %+v, %v", p, err)
	}
}

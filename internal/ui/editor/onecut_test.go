//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"onecut/internal/core/edit"
)

func TestDropDraftExtensions(t *testing.T) {
	for _, name := range []string{"legacy.YIJIAN", "new.onecut"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			if err := edit.Create(path, edit.New("原名")); err != nil {
				t.Fatal(err)
			}
			e := NewController()
			defer e.Close()
			v := &View{Editor: e, RecentPath: filepath.Join(dir, "recent-drafts.json")}
			v.filesDropped(ui.FileDrop{Paths: []string{path}}, true)
			if e.DraftPath() != path {
				t.Fatalf("opened %q, want %q: %s", e.DraftPath(), path, e.Status)
			}
			e.AddOverlay(edit.TextItem, "兼容测试")
			if err := e.Save(); err != nil {
				t.Fatal(err)
			}
			p, _, err := edit.Load(path)
			if err != nil || len(p.Items) != 1 {
				t.Fatalf("edit saved at original path: items=%d, err=%v", len(p.Items), err)
			}
			v = &View{RecentPath: v.RecentPath}
			if drafts := v.recentDrafts(); len(drafts) != 1 || drafts[0].path != path {
				t.Fatalf("recent drafts: %+v", drafts)
			}
			if err := edit.TrashDraft(path); err != nil {
				t.Fatal(err)
			}
			v.trashOnly = true
			if drafts := v.recentDrafts(); len(drafts) != 1 || drafts[0].path != path {
				t.Fatalf("trashed drafts: %+v", drafts)
			}
			if err := edit.RestoreDraft(path); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSaveDraftAs(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "旧项目.yijian")
	newPath := filepath.Join(dir, "另存.onecut")
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(old); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "原始编辑")
	v := &View{Editor: e, PickAsync: func(action FileAction, filename string, done func([]string, error)) {
		if action != SaveDraftAs || filename != "旧项目.onecut" {
			t.Fatalf("save dialog: %v, %q", action, filename)
		}
		done([]string{newPath}, nil)
	}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})
	d.Frame()
	click(t, d, "另存为")
	if e.DraftPath() != newPath {
		t.Fatalf("active draft = %q", e.DraftPath())
	}
	e.AddOverlay(edit.TextItem, "仅新草稿")
	if err := e.Save(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{old: 1, newPath: 2} {
		p, _, err := edit.Load(path)
		if err != nil || len(p.Items) != want {
			t.Fatalf("%s: items=%d, err=%v, want %d", path, len(p.Items), err, want)
		}
	}
}

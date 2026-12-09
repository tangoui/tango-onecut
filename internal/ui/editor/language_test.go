//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"

	"onecut/internal/core/apptext"
	"onecut/internal/core/edit"
)

func TestDesktopLanguage(t *testing.T) {
	if err := apptext.Use(apptext.Chinese); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = apptext.Use(apptext.Chinese) })
	dir := t.TempDir()
	preference := filepath.Join(dir, "language")
	if got, err := apptext.ReadPreference(preference); got != apptext.System || err != nil {
		t.Fatalf("first launch language = %q, %v", got, err)
	}
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, Language: apptext.Chinese, SaveLanguage: func(choice string) error {
		return apptext.SavePreference(preference, choice)
	}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1280, Height: 720, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	selectOption(t, d, "界面语言", "English")
	if got, err := apptext.ReadPreference(preference); got != apptext.English || err != nil {
		t.Fatalf("saved language = %q, %v", got, err)
	}
	if _, found := d.A11yFind(a11y.RoleButton, "New draft"); !found {
		t.Fatal("home did not switch to English")
	}
	if err := apptext.Use(apptext.Chinese); err != nil {
		t.Fatal(err)
	}
	choice, err := apptext.ReadPreference(preference)
	if err != nil || apptext.Use(choice) != nil || !apptext.IsEnglish() {
		t.Fatalf("relaunch did not restore English: %q, %v", choice, err)
	}
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("ONECUT_PHASE14_SCREENS"); dir != "" {
			savePNG(t, filepath.Join(dir, name+".png"), d.Frame())
		}
	}
	capture("home-en")
	if err := e.NewDraft(filepath.Join(dir, "我的草稿.onecut")); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "原样保留")
	if source := os.Getenv("ONECUT_PHASE14_SCREEN_MEDIA"); source != "" {
		if err := e.Import(source); err != nil {
			t.Fatal(err)
		}
		waitFrame(t, d, func() bool { return e.Picture != nil && v.LastDrawnSeq == e.serial })
	}
	for _, size := range [][2]int{{850, 560}, {1280, 720}, {1440, 900}, {1920, 1080}} {
		d.Resize(float32(size[0]), float32(size[1]))
		d.Frame()
		for _, label := range []string{"Home", "Export", "Media", "Local AI"} {
			n, found := d.A11yFind(a11y.RoleButton, label)
			if !found || n.Bounds.X < 16 || n.Bounds.Y < 12 || n.Bounds.X+n.Bounds.W > float32(size[0]-16) || n.Bounds.Y+n.Bounds.H > float32(size[1]-12) {
				t.Fatalf("%s outside %dx%d: %v", label, size[0], size[1], n.Bounds)
			}
		}
		capture(fmt.Sprintf("editor-en-%dx%d", size[0], size[1]))
	}
	d.Resize(1280, 720)
	d.Frame()
	click(t, d, "Local AI")
	lang, found := d.A11yFind(a11y.RoleCombobox, "Caption language")
	if !found || v.aiLocale != "zh-CN" {
		t.Fatalf("Chinese recognition unavailable in English UI: %v, %q", lang, v.aiLocale)
	}
	capture("ai-en")
	click(t, d, "Export")
	waitFrame(t, d, func() bool {
		return v.exportEncoderProbe != nil && v.exportThumbnail != nil
	})
	selectOption(t, d, "Export preset", "Bilibili · 1080p60")
	capture("export-en")
	click(t, d, "Cancel")
	selectOption(t, d, "Interface language", "简体中文")
	if current := e.Project(); current.Name != "我的草稿" || !slices.ContainsFunc(current.Items, func(item edit.Item) bool { return item.Kind == edit.TextItem && item.Text == "原样保留" }) {
		t.Fatal("language change modified the draft name or text overlay")
	}
	if _, found := d.A11yFind(a11y.RoleButton, "导出"); !found {
		t.Fatal("editor did not switch back to Chinese")
	}
	capture("editor-zh-1280x720")
	click(t, d, "导出")
	capture("export-zh")
	click(t, d, "取消")
	click(t, d, "首页")
	capture("home-zh")
	selectOption(t, d, "界面语言", tr("系统默认"))
	if got, err := apptext.ReadPreference(preference); got != apptext.System || err != nil {
		t.Fatalf("system preference was not persisted: %q, %v", got, err)
	}
}

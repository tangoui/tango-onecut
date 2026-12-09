//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"onecut/internal/core/edit"
)

func TestExportCodecWaitsForCapabilityProbe(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "export.onecut")); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "Video")
	v := &View{Editor: e, exportOpen: true, exportEncoderProbe: &encoderProbe{done: make(chan struct{})}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Frame()
	if _, ok := d.A11yFind(a11y.RoleCombobox, "导出编码"); ok {
		t.Fatal("export panel listed a codec before checking the encoder")
	}
}

func TestDraftCardsAndExportPanel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "周末海边.yijian")
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(path); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "周末海边")
	v := &View{Editor: e, RecentPath: filepath.Join(dir, "recent.json")}
	v.openedDraft()
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	activate := func(role a11y.Role, label string) {
		t.Helper()
		n, ok := d.A11yFind(role, label)
		if !ok {
			t.Fatalf("missing %s\n%s", label, d.AccessibilityTree().Dump())
		}
		d.Click(geom.Pt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2))
	}
	clickMenu := func(label string) { activate(a11y.RoleMenuItem, label) }
	activate(a11y.RoleButton, "剪贴板")
	clickMenu("复制片段")
	if !e.clipClipboard.Ready() {
		t.Fatal("menu did not copy the clip")
	}
	click(t, d, "导出")
	selectOption(t, d, "导出分辨率", "4K")
	selectOption(t, d, "导出帧率", "24 fps")
	selectOption(t, d, "导出格式", "视频 · MOV")
	if o := v.currentExportOptions(); o.Short != 2160 || o.FPS != 24 || o.Format != exportMOV || filepath.Ext(v.ExportFilename()) != ".mov" {
		t.Fatalf("export controls: %+v %s", o, v.ExportFilename())
	}
	if probe := v.exportEncoderProbe; probe != nil {
		waitFrame(t, d, func() bool {
			select {
			case <-v.exportEncoderProbe.done:
				return true
			default:
				return false
			}
		})
	}
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("YIJIAN_PHASE7C_SCREENS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			savePNG(t, filepath.Join(dir, name+".png"), d.Frame())
		}
	}
	capture("export")
	click(t, d, "取消")
	click(t, d, "首页")
	activate(a11y.RoleButton, "草稿菜单 周末海边")
	capture("draft-menu")
	clickMenu("创建副本")
	if _, err := os.Stat(filepath.Join(dir, "周末海边 副本.onecut")); err != nil {
		t.Fatal(err)
	}
	activate(a11y.RoleButton, "草稿菜单 周末海边")
	clickMenu("移到回收站")
	if e.DraftPath() != "" || e.Save() == nil {
		t.Fatal("trash left the old draft open for writes")
	}
	click(t, d, "回收站")
	activate(a11y.RoleButton, "草稿菜单 周末海边")
	capture("trash")
	clickMenu("恢复")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

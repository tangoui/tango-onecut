//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/edit"
)

func TestLibraryNavigationFitsWorkspace(t *testing.T) {
	labels := []string{"媒体", "音频分类", "文本", "贴纸分类", "转场", "滤镜分类", "特效分类", "本地 AI"}
	for _, size := range [][2]int{{850, 560}, {1160, 760}, {1280, 720}, {1440, 900}, {1920, 1080}} {
		name := fmt.Sprintf("%dx%d", size[0], size[1])
		t.Run(name, func(t *testing.T) {
			e := NewController()
			defer e.Close()
			if err := e.NewDraft(filepath.Join(t.TempDir(), "navigation.onecut")); err != nil {
				t.Fatal(err)
			}
			v := &View{Editor: e}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: float32(size[0]), Height: float32(size[1]), Theme: Theme(), Accessibility: true})
			defer d.Runner().Close()
			d.Frame()
			for i, label := range labels {
				n, ok := d.A11yFind(a11y.RoleButton, label)
				if !ok || n.Bounds.Y < v.libraryRect.Y || n.Bounds.Y+n.Bounds.H > v.libraryRect.Y+v.libraryRect.H {
					t.Fatalf("%s is outside the library viewport: %v, library=%v", label, n.Bounds, v.libraryRect)
				}
				click(t, d, label)
				if v.libraryTab != libraryTab(i) {
					t.Fatalf("could not open navigation item %s", label)
				}
			}
			click(t, d, "媒体")
			if dir := os.Getenv("ONECUT_PHASE14_SCREENS"); dir != "" {
				savePNG(t, filepath.Join(dir, "navigation-"+name+".png"), d.Frame())
			}
		})
	}
}

func TestPictureInPictureLayout(t *testing.T) {
	e := NewController()
	defer e.Close()
	h := edit.NewHistory(edit.New("画中画"))
	if err := h.Import(filepath.Join(t.TempDir(), "a.mp4"), 60); err != nil {
		t.Fatal(err)
	}
	if err := h.Import(filepath.Join(t.TempDir(), "b.mp4"), 60); err != nil {
		t.Fatal(err)
	}
	item := h.Project().Items[1]
	if !h.Move(item.ID, 1, 0) {
		t.Fatal("could not move clip to the overlay track")
	}
	before, _ := h.Project().Item(item.ID)
	e.history, e.SelectedID = h, item.ID
	v := &View{Editor: e}
	d := ui.NewDriver(func(c *ui.Context) {
		ui.Row(c, func() { v.inspector(c, e.Project(), 300) }, layout.Fill())
	}, ui.DriverOptions{Width: 300, Height: 550, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Frame()
	selectOption(t, d, "画中画布局", "右下角")
	d.Frame()
	preview := e.propertyPreview.after.Appearance()
	if preview.X <= 0 || preview.Y <= 0 || preview.Scale >= 50 {
		t.Fatalf("unexpected preview transform: %+v", preview)
	}
	if actual, _ := e.Project().Item(item.ID); actual != before {
		t.Fatalf("layout was committed before Apply: %+v", actual)
	}
	click(t, d, "应用")
	if actual, _ := e.Project().Item(item.ID); actual.Appearance() != preview {
		t.Fatalf("layout did not commit: %+v", actual)
	}
	if !h.Undo() {
		t.Fatal("layout could not be undone")
	}
	if actual, _ := h.Project().Item(item.ID); actual != before {
		t.Fatalf("undo did not restore the previous layout: %+v", actual)
	}
}

func TestPlatformExportPreset(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "export.onecut")); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "Video")
	e.Ratio(edit.Tall)
	v := &View{Editor: e, exportOpen: true}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	selectOption(t, d, "导出预设", "B 站 · 1080p60")
	o := v.currentExportOptions()
	s, err := o.settings(e.Project().Ratio)
	if err != nil || o.Format != exportMP4 || filepath.Ext(v.ExportFilename()) != ".mp4" || s.Width != 1080 || s.Height != 1920 || s.FPS != 60 {
		t.Fatalf("Bilibili options: %+v, settings %+v, %v", o, s, err)
	}
	selectOption(t, d, "导出帧率", "30 fps")
	if o := v.currentExportOptions(); o.FPS != 30 || o.Short != 1080 {
		t.Fatalf("manual override: %+v", o)
	}
}

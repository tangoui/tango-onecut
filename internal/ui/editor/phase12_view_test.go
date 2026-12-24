//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/layout"
	"onecut/internal/core/edit"
)

func TestExportPreviewUsesImportedCover(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "cover.yijian")); err != nil {
		t.Fatal(err)
	}
	e.AddOverlay(edit.TextItem, "Timeline")
	img := image.NewRGBA(image.Rect(0, 0, 80, 40))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "cover.png")
	savePNG(t, path, img)
	if err := e.importCover(path); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e, exportOpen: ui.NewSignal(true)}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
	defer d.Runner().Close()

	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		frame := d.Frame()
		// The only magenta pixels in the editor belong to the imported image.
		for y := 80; y < 480; y += 4 {
			for x := 250; x < 490; x += 4 {
				if pixel := frame.RGBAAt(x, y); pixel.R > 240 && pixel.G < 12 && pixel.B > 240 {
					return
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("export modal did not paint the imported cover")
}

func TestInspectorScrollsWhileApplyIsVisible(t *testing.T) {
	e := NewController()
	defer e.Close()
	p := edit.NewHistory(edit.New("Inspector"))
	if err := p.Import(filepath.Join(t.TempDir(), "fixture.mp4"), 30); err != nil {
		t.Fatal(err)
	}
	e.history = p
	e.SelectedID = p.Project().Items[0].ID
	v := &View{Editor: e}
	d := ui.NewDriver(func(c *ui.Context) {
		ui.Row(c, func() { v.inspector(c, e.Project(), 280) }, layout.Fill())
	}, ui.DriverOptions{Width: 280, Height: 340, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Frame()
	if err := d.A11yPerform(a11y.RoleSlider, "圆角 %滑块", a11y.SetValue, "30"); err != nil {
		t.Fatal(err)
	}
	d.Frame()
	apply, ok := d.Find("应用")
	if !ok || apply.Bottom() > 340 {
		t.Fatalf("Apply is outside the panel: %v", apply)
	}
	if _, ok := d.FindText("属性滚动区域"); !ok {
		t.Fatal("missing property scroll viewport")
	}
	for _, tab := range []string{"音频", "调节", "调色", "动画", "蒙版", "抠像", "变速", "画面"} {
		click(t, d, tab)
		d.Scroll(geom.Pt(133, 220), 160)
	}
	bg, ok := d.A11yFind(a11y.RoleCombobox, "背景模式")
	if !ok || bg.Bounds.Y+bg.Bounds.H >= apply.Y {
		t.Fatalf("Background Mode cannot be scrolled above Apply: %v, %v", bg, apply)
	}
	if err := d.A11yPerform(a11y.RoleCombobox, "背景模式", a11y.SetValue, "blur"); err != nil {
		t.Fatal(err)
	}
	if e.Project().Items[0].Background.Mode != edit.BackgroundBlur || v.inspectorUI.style.Radius != 30 {
		t.Fatal("background edit did not retain pending radius")
	}
}

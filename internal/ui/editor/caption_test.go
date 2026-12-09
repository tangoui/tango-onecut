//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"

	"onecut/internal/core/apptext"
)

func TestIntegratedCaption(t *testing.T) {
	for _, lang := range []string{apptext.Chinese, apptext.English} {
		t.Run(lang, func(t *testing.T) {
			if err := apptext.Use(lang); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = apptext.Use(apptext.Chinese) })
			e := NewController()
			defer e.Close()
			v := &View{Editor: e, CustomCaption: true, Language: lang}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 850, Height: 560, Theme: Theme(), Accessibility: true})
			defer d.Runner().Close()
			e.SetWake(d.Runner().Invalidate)
			d.Frame()
			loc := ui.ZhCN
			if lang == apptext.English {
				loc = ui.EnUS
			}
			check := func(label string) a11y.Rect {
				t.Helper()
				n, ok := d.A11yFind(a11y.RoleButton, label)
				if !ok || n.Bounds.W <= 0 || n.Bounds.Y < 0 || n.Bounds.Y+n.Bounds.H > 46 || n.Bounds.X < 0 || n.Bounds.X+n.Bounds.W > 850.1 {
					t.Fatalf("caption button %q misplaced: %+v", label, n)
				}
				return n.Bounds
			}
			check(loc.Close)
			if err := e.NewDraft(filepath.Join(t.TempDir(), "Demo.onecut")); err != nil {
				t.Fatal(err)
			}
			d.Frame()
			check(tr("首页"))
			x := check(tr("导出"))
			m := check(loc.TitleBar.Minimize)
			if x.X+x.W > m.X {
				t.Fatal("export overlaps window controls")
			}
			check(loc.TitleBar.Maximize)
			check(loc.Close)
			if dir := os.Getenv("ONECUT_CAPTION_SCREENS"); dir != "" {
				v.setLibrary(libraryText)
				d.Resize(1440, 900)
				savePNG(t, filepath.Join(dir, "caption-"+lang+".png"), d.Frame())
			}
		})
	}
}

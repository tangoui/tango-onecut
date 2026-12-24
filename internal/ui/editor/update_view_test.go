//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"onecut/internal/core/appupdate"
)

func TestUpdateFromHome(t *testing.T) {
	e := NewController()
	defer e.Close()
	v := &View{Editor: e}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 850, Height: 560, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()

	d.Frame()
	click(t, d, "检查更新")
	if !field(&v.update.open).Peek() {
		t.Fatal("home action did not open updates")
	}
	v.cancelUpdate()
	ctx, cancel := context.WithCancel(context.Background())
	v.update = updateDialog{open: ui.NewSignal(true), cancel: cancel, pending: make(chan updateResult, 1)}
	v.update.pending <- updateResult{err: appupdate.ErrNoRelease}
	e.events.update.Notify()
	d.Frame()
	if ctx.Err() == nil || v.update.pending != nil {
		t.Fatal("check did not finish")
	}
	if _, ok := d.A11yFind(a11y.RoleButton, "重新检查"); !ok {
		t.Fatal("retry button missing")
	}
	saved := ""
	v.OpenInstaller = func(path string) error { saved = path; return nil }
	v.update.result = updateResult{release: &appupdate.Release{}, path: "verified-installer"}
	e.events.update.Notify()
	d.Frame()
	click(t, d, "打开安装包")
	if saved != "verified-installer" {
		t.Fatal("verified package was not handed to the system")
	}
}

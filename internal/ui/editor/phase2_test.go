//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"crypto/sha256"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"

	"onecut/internal/core/edit"
)

func phase2Dir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("YIJIAN_PHASE2_REPORT")
	if dir == "" {
		t.Skip("set YIJIAN_PHASE2_REPORT to run with generated media")
	}
	return dir
}

func TestPhase2RelinkAndProxyInvalidation(t *testing.T) {
	report := phase2Dir(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "input.mov")
	a, b := filepath.Join(report, "source-a.mov"), filepath.Join(report, "source-b.mov")
	if err := os.Link(b, path); err != nil {
		t.Fatal(err)
	}
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, Pick: func(op FileAction) (string, error) { return a, nil }}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 850, Height: 560, Theme: Theme()})
	e.SetWake(d.Runner().Invalidate)
	if err := e.NewDraft(filepath.Join(dir, "relink.yijian")); err != nil {
		t.Fatal(err)
	}
	if err := e.Import(path); err != nil {
		t.Fatal(err)
	}
	e.Seek(30)
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial && e.ProxyReady })
	old := sha256.Sum256(e.Picture.Pix)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, path); err != nil {
		t.Fatal(err)
	}
	e.Seek(30)
	if e.ProxyReady || e.Picture != nil {
		t.Fatal("same-path replacement retained cached pixels")
	}
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial && e.ProxyReady })
	if got := sha256.Sum256(e.Picture.Pix); got == old {
		t.Fatal("replacement returned old pixels")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	e.Seek(30)
	d.Frame()
	click(t, d, "重定位")
	if got := e.Project().Assets[0].Path; got != a {
		t.Fatalf("relink path %s", got)
	}
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
	if sha256.Sum256(e.Picture.Pix) == old {
		t.Fatal("relink returned old source")
	}
}

func TestPhase2NativeEditing(t *testing.T) {
	report := phase2Dir(t)
	dir, err := os.MkdirTemp(report, "edit-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("evidence: %s", dir)
	draft, out := filepath.Join(dir, "edit.yijian"), filepath.Join(dir, "edit.mp4")
	paths := []string{filepath.Join(report, "source-a.mov"), filepath.Join(report, "source-b.mov")}
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, Pick: func(action FileAction) (string, error) {
		switch action {
		case NewDraft, OpenDraft:
			return draft, nil
		case ExportVideo:
			return out, nil
		}
		return "", nil
	}, PickVideos: func() ([]string, error) { return paths, nil }}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	click(t, d, "新建草稿")
	click(t, d, "导入视频")
	click(t, d, "撤销")
	if len(e.Project().Assets) != 0 {
		t.Fatal("one undo should remove the batch")
	}
	click(t, d, "重做")
	click(t, d, "增轨")
	p := e.Project()
	if len(p.Assets) != 2 || p.Lanes != 2 {
		t.Fatalf("import and add lane: %+v", p)
	}
	a, b := p.Items[0], p.Items[1]
	x := func(frame int) float32 { return v.timelineUI.x(frame) }
	y := func(lane int) float32 {
		return v.timelineUI.rect.Y + rulerHeight + float32(lane)*laneHeight + laneHeight/2
	}
	center := func(frame, lane int) geom.Point { return geom.Pt(x(frame), y(lane)) }
	at := func(id int) edit.Item {
		c, ok := e.Project().Item(id)
		if !ok {
			t.Fatalf("missing item %d", id)
		}
		return c
	}
	d.Drag(geom.Pt(x(a.End())-3, y(0)), geom.Pt(x(90)-3, y(0)))
	if at(a.ID).End() != 90 || at(b.ID).Start != 90 {
		t.Fatalf("right trim ripple: %+v", e.Project().Items)
	}
	click(t, d, "撤销")
	if at(a.ID).End() != 270 {
		t.Fatal("one undo must restore entire drag")
	}
	click(t, d, "重做")
	d.Drag(center(110, 0), center(50, 1))
	if c := at(b.ID); c.Track != 1 || c.Start != 30 {
		t.Fatalf("cross-track: %+v", c)
	}
	click(t, d, "绑定主轨")
	if at(b.ID).Anchor != a.ID {
		t.Fatal("clip not bound")
	}
	// Secondary picture and audio are now part of the phase 3 scene.
	if layers := e.Project().Scene(50); len(layers) != 2 {
		t.Fatalf("secondary scene: %+v", layers)
	}

	anchor := center(120, 0)
	d.Move(anchor)
	before := v.timelineUI.timeAt(anchor.X)
	d.Scroll(anchor, -150)
	if after := v.timelineUI.timeAt(anchor.X); math.Abs(after-before) > .01 || v.timelineUI.scale == 2 {
		t.Fatalf("pointer zoom anchor: %f to %f", before, after)
	}
	d.Scroll(anchor, 150)
	waitFrame(t, d, func() bool {
		aVisual, bVisual := e.Visuals[a.Asset], e.Visuals[b.Asset]
		return aVisual != nil && bVisual != nil && len(aVisual.Wave) > 0 && len(bVisual.Thumbs) > 0
	})
	screenshot := func(name string) {
		t.Helper()
		f, er := os.Create(filepath.Join(dir, name))
		if er != nil {
			t.Fatal(er)
		}
		if er := errors.Join(png.Encode(f, d.Frame()), f.Close()); er != nil {
			t.Fatal(er)
		}
	}
	screenshot("secondary.png")
	click(t, d, "主轨磁吸")
	d.Drag(center(15, 0), center(29, 0))
	if at(a.ID).Start != 14 || at(b.ID).Start != 44 {
		t.Fatalf("bound motion: %+v", e.Project().Items)
	}
	click(t, d, "撤销")
	if at(a.ID).Start != 0 || at(b.ID).Start != 30 {
		t.Fatal("bound move failed undo")
	}
	d.Drag(center(50, 1), center(125, 0))
	if moved := at(b.ID); moved.Track != 0 || moved.Start != 105 || moved.Anchor != 0 {
		t.Fatalf("move to main with gap: %+v", moved)
	}
	if e.Project().Magnet {
		t.Fatal("magnet still on")
	}
	// Keyboard events reach the focused native timeline after clicking the ruler.
	ruler := v.timelineUI.rect.Y + 5
	d.Click(geom.Pt(x(15), ruler))
	d.Key(input.KeyQ, 0)
	if at(a.ID).In != 15 || at(a.ID).Start != 15 {
		t.Fatalf("Q trim: %+v", at(a.ID))
	}
	d.Click(geom.Pt(x(195), ruler))
	d.Key(input.KeyW, 0)
	if at(b.ID).End() != 195 {
		t.Fatalf("W trim: %+v", at(b.ID))
	}
	d.Click(geom.Pt(x(135), ruler))
	click(t, d, "定格")
	p = e.Project()
	if p.Length() != 285 {
		t.Fatalf("freeze: %+v", p.Items)
	}
	c, source, ok := p.Sample(200)
	if !ok || !c.Frozen || source != 30 {
		t.Fatalf("hold: %+v %d", c, source)
	}
	if _, _, ok := p.Sample(100); ok {
		t.Fatal("gap resolved to media")
	}
	click(t, d, "首页")
	click(t, d, "打开草稿")
	if e.Length != 285 || len(e.Project().Assets) != 2 {
		t.Fatalf("reopen %+v", e.Project())
	}
	seekUI(t, d, 100)
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == e.serial })
	if e.Picture != blackPicture {
		t.Fatal("gap is not black")
	}
	seekUI(t, d, 150)
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == e.serial })
	if e.PicturePTS != 1_000_000 {
		t.Fatalf("held source time %d", e.PicturePTS)
	}
	screenshot("editor.png")
	click(t, d, "导出")
	waitForExportEncoder(t, d)
	click(t, d, "选择保存位置")
	waitFrame(t, d, func() bool { return !e.Exporting() })
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("export %s: %v", e.Status, err)
	}
}

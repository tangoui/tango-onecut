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

func TestTextInspectorPreview(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "text.yijian")); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})

	d.Frame()
	click(t, d, "文本")
	click(t, d, "应用花字 日出")
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
	original := e.Project().Items[0]
	base := e.Picture
	changeText := func(value string) {
		t.Helper()
		if err := d.A11yPerform(a11y.RoleTextbox, "文字内容", a11y.SetValue, value); err != nil {
			t.Fatal(err)
		}
	}
	changeText("ABC")
	waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && e.Picture != base })
	if e.Project().Items[0] != original || channelDelta(e.Picture, base) == 0 {
		t.Fatal("draft text did not appear in preview independently of history")
	}
	click(t, d, "取消")
	waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && channelDelta(e.Picture, base) == 0 })
	changeText("DEF")
	apply, ok := d.A11yFind(a11y.RoleButton, "应用")
	if !ok || apply.Bounds.X+apply.Bounds.W > 1150 {
		t.Fatalf("clipped Apply button: %+v", apply)
	}
	click(t, d, "应用")
	if e.Project().Items[0].Text == original.Text {
		t.Fatal("apply did not save the edited text")
	}
	e.Undo()
	if e.Project().Items[0] != original {
		t.Fatal("one undo did not restore the original clip")
	}
	e.Redo()
	if e.Project().Items[0].Text == original.Text {
		t.Fatal("redo did not restore edited clip")
	}
}

func TestCanvasTracksSelectedStickerPreview(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "stickers.yijian")); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})

	d.Frame()
	click(t, d, "贴纸分类")
	click(t, d, "添加闪电")
	lower := e.SelectedID
	e.AddOverlay(edit.StickerItem, "star")
	upper := e.SelectedID
	star, _ := e.Project().Item(upper)
	style := star.Appearance()
	style.X = -20
	e.Style(star.ID, style, star.Text)
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
	d.Frame()
	topBox := v.canvasBox
	e.Select(lower)
	d.Frame()
	if v.canvasBox.Empty() || topBox.Empty() || v.canvasBox.Center().X <= topBox.Center().X || v.canvasRotate.Empty() {
		t.Fatalf("selection did not follow lower sticker, lower %v upper %v", v.canvasBox, topBox)
	}
	// A live transform moves the selected geometry before it reaches history.
	if err := d.A11yPerform(a11y.RoleSlider, "水平位置滑块", a11y.SetValue, "4"); err != nil {
		t.Fatal(err)
	}
	d.Frame()
	if got := (v.canvasBox.Center().X - v.Stage.X) / v.Stage.W; got < .53 || got > .55 {
		t.Fatalf("selection did not follow live transform: %.3f", got)
	}
	if _, ok := d.A11yFind(a11y.RoleButton, "添加星形"); !ok {
		t.Fatal("star button missing its accessible name")
	}
}

func TestTextPanelScreenshots(t *testing.T) {
	dir := os.Getenv("YIJIAN_TEXT_SCREENS")
	if dir == "" {
		t.Skip("set YIJIAN_TEXT_SCREENS for offscreen captures")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "周末海边 Vlog.yijian")); err != nil {
		t.Fatal(err)
	}
	if fixture := os.Getenv("YIJIAN_TEXT_SCREEN_VIDEO"); fixture != "" {
		if err := e.Import(fixture); err != nil {
			t.Fatal(err)
		}
	}
	v := &View{Editor: e}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1600, Height: 1000, Theme: Theme(), Accessibility: true})

	capture := func(name string) {
		t.Helper()
		d.Move(geom.Pt(2, 2))
		waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
		savePNG(t, filepath.Join(dir, name+".png"), d.Frame())
	}
	d.Frame()
	click(t, d, "文本")
	click(t, d, "应用花字 日出")
	capture("word-art")
	id := e.SelectedID
	v.Dispatch(func() { v.textLibraryTab = "模板" })
	capture("templates")
	v.Dispatch(func() { v.textLibraryTab = "字体" })
	capture("fonts")
	v.Dispatch(func() { v.textLibraryTab = "花字" })
	v.Dispatch(func() { v.inspectorTab = "花字" })
	capture("text-properties")
	v.Dispatch(func() { v.inspectorTab = "动画" })
	capture("text-animation")
	click(t, d, "贴纸分类")
	click(t, d, "添加心形")
	capture("stickers")
	e.Select(id)
	line := edit.Caption{Start: 0, End: 60, Text: "周末，去海边", Style: edit.CaptionStyle{Text: edit.WordArt[4].Style, Y: 30}}
	e.replaceCaptions([]edit.Caption{line})
	v.setLibrary(libraryAI)
	v.selectCaption(0, line)
	capture("caption")
	click(t, d, "编辑字幕轨样式")
	capture("caption-track")
}

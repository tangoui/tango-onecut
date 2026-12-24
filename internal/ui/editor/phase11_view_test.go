//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangoui/tango/ui"

	"onecut/internal/core/edit"
)

func TestPhase11EditorControls(t *testing.T) {
	src, out := os.Getenv("YIJIAN_PHASE11_SOURCE"), os.Getenv("YIJIAN_PHASE11_SCREENS")
	if src == "" || out == "" {
		t.Skip("requires the phase 11 source and screenshot directory")
	}
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "OneCut 外观.onecut")); err != nil {
		t.Fatal(err)
	}
	if err := e.Import(src); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e}
	v.openedDraft()
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})

	item := e.Project().Items[0]
	e.Select(item.ID)
	screenshot := func(name string, labels ...string) {
		t.Helper()
		waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
		output := d.Frame()
		tree := d.AccessibilityTree().Dump()
		for _, label := range labels {
			if !strings.Contains(tree, label) {
				t.Fatalf("%s: missing %q\n%s", name, label, tree)
			}
		}
		savePNG(t, filepath.Join(out, name+".png"), output)
	}
	p := e.Project()
	rows := []speechCandidate{{edit.Interval{Start: 34, End: 43}, "um", false}, {edit.Interval{Start: 66, End: 74}, "we should", true}}
	spans := []edit.Interval{rows[0].Interval, rows[1].Interval}
	e.speechReview = &speechReview{pauseReview{p, item, spans, []bool{true, false}}, rows}
	v.Dispatch(func() { v.libraryTab, v.aiFocus = libraryAI, aiSpeech })
	screenshot("speech", "返回检测设置", "确认剪除已勾选口误")
	click(t, d, "确认剪除已勾选口误")
	if e.Project().Length() != p.Length()-9 {
		t.Fatal("confirmed cut did not reach the timeline")
	}
	e.Undo()
	if !e.history.ReplaceLyrics([]edit.Caption{{Start: 15, End: 65, Text: "清晨的光引我们回家"}}) {
		t.Fatal("lyric fixture")
	}
	e.edited()
	e.Seek(26)
	v.Dispatch(func() { v.aiFocus = aiLyrics })
	screenshot("lyrics", "识别歌词", "隐藏歌词轨")

	v.setLibrary(libraryMedia)
	e.Select(item.ID)
	if !e.history.SetRatio(edit.Tall) {
		t.Fatal("portrait fixture")
	}
	img := image.NewRGBA(image.Rect(0, 0, 24, 18))
	for y := range 18 {
		for x := range 24 {
			img.SetRGBA(x, y, color.RGBA{R: byte(70 + x*5), G: byte(90 + y*5), B: 150, A: 255})
		}
	}
	path := filepath.Join(t.TempDir(), "background.png")
	savePNG(t, path, img)
	v.backgroundTarget = item.ID
	v.Pick = func(action FileAction) (string, error) { return path, nil }
	for _, bg := range []edit.CanvasBackground{
		{Mode: edit.BackgroundColor, Color: 0x24387c}, {Mode: edit.BackgroundBlur, Blur: 70},
		{Mode: edit.BackgroundImage, Image: path},
	} {
		if bg.Mode == edit.BackgroundImage {
			v.Choose(ImportBackgroundImage)
		} else {
			e.history.SetBackground(item.ID, bg, false)
			e.edited()
		}
		screenshot(bg.Mode, "背景模式", "背景应用到全部片段")
	}
	if !e.history.SetKeyframe(item.ID, edit.KeyRadius, 0, 0, edit.Linear) ||
		!e.history.SetKeyframe(item.ID, edit.KeyRadius, 26, 85, edit.Linear) {
		t.Fatal("round fixture")
	}
	e.edited()
	screenshot("round", "圆角 %滑块")
	field(&v.exportOpen).Set(true)
	d.Frame()
	click(t, d, "用当前帧作封面")
	if e.Project().Cover != (edit.Cover{Kind: edit.CoverFrame, Frame: 26}) {
		t.Fatalf("wrong selection: %+v", e.Project().Cover)
	}
	screenshot("cover", "定位到封面帧", "导入封面图片")
}

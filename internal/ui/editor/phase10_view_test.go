//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"

	"onecut/internal/core/edit"
)

func TestPhase10EditorControls(t *testing.T) {
	source := os.Getenv("YIJIAN_PHASE10_SOURCE")
	if source == "" {
		t.Skip("requires the color and audio fixture")
	}
	e := NewController()
	defer e.Close()
	dir := t.TempDir()
	if err := e.NewDraft(filepath.Join(dir, "调色与音频.yijian")); err != nil {
		t.Fatal(err)
	}
	if err := e.Import(source); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e, RecentPath: filepath.Join(dir, "recent.json")}
	v.openedDraft()
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	id := e.Project().Items[0].ID
	e.Select(id)
	waitFrame(t, d, func() bool { return e.ReadyToPlay() && e.PictureSeq == e.serial })
	capture := func(name string) {
		t.Helper()
		if out := os.Getenv("YIJIAN_PHASE10_SCREENS"); out != "" {
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
			savePNG(t, filepath.Join(out, name+".png"), d.Frame())
		}
	}
	click(t, d, "调色")
	click(t, d, "添加红色色相关键帧")
	if item, _ := e.Project().Item(id); len(item.KeyframesFor(edit.GradeHSLKey(0, 0))) != 1 {
		t.Fatal("HSL control did not create a keyframe")
	}
	capture("hsl")
	click(t, d, "曲线")
	d.Frame()
	box := v.gradeUI.graph
	if box.Empty() {
		t.Fatal("grade curve did not lay out")
	}
	d.Drag(box.Center(), geom.Pt(box.Center().X-7, box.Center().Y-12))
	if item, _ := e.Project().Item(id); item.Grade.Point(0, 2).Y <= 500 {
		t.Fatalf("curve point did not follow drag: %+v", item.Grade.Point(0, 2))
	}
	capture("curves")
	click(t, d, "LUT")
	cube := phase10Cube(t)
	v.Pick = func(action FileAction) (string, error) {
		if action != ImportGradeLUT {
			t.Fatalf("unexpected file action %d", action)
		}
		return cube, nil
	}
	click(t, d, "导入 3D LUT")
	if item, _ := e.Project().Item(id); item.Grade.Strength != 100 || filepath.Dir(item.Grade.LUT) != filepath.Join(dir, "luts") {
		t.Fatalf("LUT was not imported into the draft folder: %+v", item.Grade)
	}
	capture("lut")
	click(t, d, "音频分类")
	e.startVoiceover(func(_ context.Context, write func([]byte)) (func(), error) {
		write(make([]byte, 48000*4))
		return func() {}, nil
	})
	capture("voiceover")
	e.stopVoiceover(false)
	waitFrame(t, d, func() bool { return e.voiceover == nil && e.ReadyToPlay() })
	if len(e.Project().Items) != 2 {
		t.Fatal("simulated recording did not reach the timeline")
	}
	e.Select(id)
	d.Frame()
	click(t, d, "音频")
	if err := d.A11yPerform(a11y.RoleSlider, "降噪强度 %滑块", a11y.SetValue, "70"); err != nil {
		t.Fatalf("%v\n%s", err, d.AccessibilityTree().Dump())
	}
	click(t, d, "处理降噪")
	waitFrame(t, d, func() bool { return e.audioTool == nil })
	if item, _ := e.Project().Item(id); item.Denoise != 70 {
		t.Fatalf("denoise did not complete: %s", e.Status)
	}
	capture("denoise")
	e.Seek(15)
	d.Frame()
	click(t, d, "添加或删除播放头踩点")
	if p := e.Project(); len(p.Beats) != 1 || p.Beats[0] != 15 {
		t.Fatalf("manual beat did not reach the draft: %+v", p.Beats)
	}
	capture("beats")
	v.setLibrary(libraryAI)
	d.Frame()
	caption := filepath.Join(dir, "captions.srt")
	if err := os.WriteFile(caption, []byte("1\n00:00:00,500 --> 00:00:01,500\n导入字幕示例\n"), 0600); err != nil {
		t.Fatal(err)
	}
	v.Pick = func(action FileAction) (string, error) {
		if action != ImportSubtitles {
			t.Fatalf("unexpected file action %d", action)
		}
		return caption, nil
	}
	click(t, d, "导入字幕")
	if p := e.Project(); len(p.Captions) != 1 || p.Captions[0].Start != 15 {
		t.Fatalf("subtitle was not imported: %+v", p.Captions)
	}
	capture("subtitles")
	click(t, d, "批量平移字幕")
	capture("subtitle-shift")
}

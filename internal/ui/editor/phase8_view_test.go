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

func TestPhase8EditorControls(t *testing.T) {
	fixtures := os.Getenv("YIJIAN_PHASE8_FIXTURES")
	if fixtures == "" {
		t.Skip("requires the phase 8 synthetic media")
	}
	e := NewController()
	defer e.Close()
	dir := t.TempDir()
	if err := e.NewDraft(filepath.Join(dir, "第 8 批.yijian")); err != nil {
		t.Fatal(err)
	}
	if err := e.Import(filepath.Join(fixtures, "green-60.mov")); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e, RecentPath: filepath.Join(dir, "recent.json")}
	v.openedDraft()
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	id := e.Project().Items[0].ID
	e.Select(id)
	item := func() edit.Item {
		i, _ := e.Project().Item(id)
		return i
	}
	perform := func(role a11y.Role, name string, action a11y.Action, value string) {
		t.Helper()
		if err := d.A11yPerform(role, name, action, value); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, d.AccessibilityTree().Dump())
		}
	}
	capture := func(name string) {
		t.Helper()
		if out := os.Getenv("YIJIAN_PHASE8_SCREENS"); out != "" {
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
			waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
			savePNG(t, filepath.Join(out, name+".png"), d.Frame())
		}
	}
	d.Frame()
	waitFrame(t, d, func() bool { return e.ReadyToPlay() && e.PictureSeq == e.serial })
	click(t, d, "添加水平位置关键帧")
	if points := item().KeyframesFor(edit.KeyX); len(points) != 1 || points[0].At != 0 {
		t.Fatalf("first keyframe: %+v", points)
	}
	e.Seek(32)
	d.Settle()
	perform(a11y.RoleSlider, "水平位置滑块", a11y.SetValue, "18")
	if points := item().KeyframesFor(edit.KeyX); len(points) != 2 || points[1].Value != 18 {
		t.Fatalf("automatic keyframe: %+v", points)
	}
	click(t, d, "上一个水平位置关键帧")
	if e.Head != 0 {
		t.Fatalf("seek previous: %d", e.Head)
	}
	click(t, d, "下一个水平位置关键帧")
	if e.Head != 32 {
		t.Fatalf("seek next: %d", e.Head)
	}
	capture("keyframes")
	click(t, d, "蒙版")
	perform(a11y.RoleCombobox, "蒙版形状", a11y.SetValue, "圆形")
	if item().Mask.Kind != "circle" {
		t.Fatalf("mask: %+v", item().Mask)
	}
	click(t, d, "添加蒙版水平位置关键帧")
	waitFrame(t, d, func() bool { return !v.maskCanvas.Empty() && e.PictureSeq == e.serial })
	point := v.maskHandles[0]
	d.Drag(point, geom.Pt(point.X+16, point.Y+5))
	if item().ValueAt(edit.KeyMaskX, 32) <= 0 || item().Mask.Y <= 0 {
		t.Fatalf("canvas mask position: %+v, keyframes=%+v", item().Mask, item().KeyframesFor(edit.KeyMaskX))
	}
	capture("mask")
	click(t, d, "抠像")
	click(t, d, "从画布取色")
	waitFrame(t, d, func() bool { return e.pickImage != nil && !v.canvasBox.Empty() })
	d.Click(geom.Pt(v.canvasBox.X+v.canvasBox.W*.25, v.canvasBox.Y+v.canvasBox.H*.18))
	if k := item().Chroma; !k.Enabled || k.Color>>8&255 < 170 {
		t.Fatalf("color picker: %+v", k)
	}
	capture("chroma")
	click(t, d, "变速")
	click(t, d, "曲线")
	perform(a11y.RoleCombobox, "曲线预设", a11y.SetValue, "英雄时刻")
	capture("curve")
	if !e.history.SetSpeedCurve(id, v.curveUI.points) {
		t.Fatal("apply preset curve")
	}
	e.edited()
	if item().Curve == nil || item().Duration == 180 {
		t.Fatalf("curve duration: %d", item().Duration)
	}
	e.reverse(item())
	if e.reversing == nil {
		t.Fatal("reverse job did not start")
	}
	e.cancelReverse()
	if item().Reversed {
		t.Fatal("cancel changed clip direction")
	}
	e.reverse(item())
	waitFrame(t, d, func() bool { return e.reversing == nil })
	if !item().Reversed {
		t.Fatalf("reverse did not commit: %s", e.Status)
	}
	e.Undo()
	if item().Reversed || item().Curve == nil {
		t.Fatal("undo did not restore forward curve")
	}
}

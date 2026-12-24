//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"math"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
)

type maskGesture struct {
	item   edit.Item
	mask   edit.Mask
	start  geom.Point
	handle int
}

func (v *View) maskSettings(c *ui.Context, item edit.Item) {
	e := v.Editor
	m := item.Mask
	commit := func() {
		if m != item.Mask && e.history.SetCutouts(item.ID, m, item.Chroma) {
			e.edited()
		}
	}
	kind := m.Kind
	v.selectPreset(c, tr("蒙版形状"), &kind, edit.MaskKinds, func() {
		if kind != m.Kind {
			if kind == "" || m.Kind == "" {
				m = edit.DefaultMask(kind)
			} else {
				m.Kind = kind
			}
		}
		commit()
	})
	if m.Kind != "" {
		section(c, tr("蒙版参数"), func() {
			v.keyAdjustment(c, item, edit.KeyMaskX, "蒙版水平位置", &m.X, -100, 100, commit)
			v.keyAdjustment(c, item, edit.KeyMaskY, "蒙版垂直位置", &m.Y, -100, 100, commit)
			v.keyAdjustment(c, item, edit.KeyMaskW, "蒙版宽度 %", &m.Width, 1, 200, commit)
			v.keyAdjustment(c, item, edit.KeyMaskH, "蒙版高度 %", &m.Height, 1, 200, commit)
			v.keyAdjustment(c, item, edit.KeyMaskRotate, "蒙版旋转", &m.Rotation, -360, 360, commit)
			v.keyAdjustment(c, item, edit.KeyMaskFeather, "羽化 %", &m.Feather, 0, 100, commit)
			if m.Kind == "rectangle" {
				v.keyAdjustment(c, item, edit.KeyMaskRound, "圆角 %", &m.Round, 0, 100, commit)
			}
			if checked := ui.NewSignal(m.Invert); ui.Checkbox(c, tr("反转蒙版"), checked).Changed() {
				m.Invert = checked.Peek()
				commit()
				v.formChanged()
			}
		})
	}

}

func (v *View) chromaSettings(c *ui.Context, item edit.Item) {
	e := v.Editor
	k := item.Chroma
	commit := func() {
		if k != item.Chroma && e.history.SetCutouts(item.ID, item.Mask, k) {
			e.edited()
		}
	}
	section(c, tr("色度抠图"), func() {
		if enabled := ui.NewSignal(k.Enabled); ui.Switch(c, enabled).Small().A11yLabel(tr("启用色度抠图")).Changed() {
			k.Enabled = enabled.Peek()
			if k.Enabled && k == (edit.Chroma{Enabled: true}) {
				k = edit.Chroma{Enabled: true, Color: 0x00ff00, Strength: 40, Smooth: 20, Spill: 45}
			}
			commit()
			v.formChanged()
		}
		ui.Row(c, func() {
			ui.Div(c, layout.Size(23, 20)).Bg(rgb(k.Color)).Radius(4).Label(fmt.Sprintf(tr("抠图颜色 #%06X"), k.Color))
			name := "从画布取色"
			if e.pickID == item.ID {
				name = "取消取色"
			}
			v.button(c, name, lucide.Pipette, e.Head < item.Start || e.Head >= item.End(), func() {
				e.Pause()
				if e.pickID == item.ID {
					e.pickID = 0
				} else {
					e.pickID = item.ID
				}
				e.needPicture()
			})
		}, layout.Middle(), layout.Gap(7))
		if k.Enabled {
			v.adjustment(c, tr("抠图强度 %"), &k.Strength, 0, 100, commit)
			v.adjustment(c, tr("边缘平滑 %"), &k.Smooth, 0, 100, commit)
			v.adjustment(c, tr("溢色去除 %"), &k.Spill, 0, 100, commit)
		}
	})

	if item.Matte.Key != "" {
		section(c, tr("人像抠像"), func() {
			v.button(c, tr("遮罩参数"), lucide.SlidersHorizontal, false, func() { v.matteEdit = &matteEdit{item.ID, item.Matte} })
			v.button(c, tr("移除人像抠像"), lucide.Eraser, false, func() { e.setMatte(item.ID, edit.Matte{}) })
		})
	}
}

func (v *View) paintMask(l *paint.List, box geom.Rect, item edit.Item, rotation float64) {
	if item.Mask.Kind == "" || v.inspectorTab != "蒙版" {
		return
	}
	v.maskCanvas = box
	m := item.Mask
	commit := func() {
		if m != item.Mask && e.history.SetCutouts(item.ID, m, item.Chroma) {
			e.edited()
		}
	}
	center := box.Center()
	center = rotatedPoint(center, box.W*float32(m.X)/100, box.H*float32(m.Y)/100, rotation)
	dx, dy := box.W*float32(m.Width)/200, box.H*float32(m.Height)/200
	angle := rotation + float64(m.Rotation)
	corners := [4]geom.Point{
		rotatedPoint(center, -dx, -dy, angle), rotatedPoint(center, dx, -dy, angle),
		rotatedPoint(center, dx, dy, angle), rotatedPoint(center, -dx, dy, angle),
	}
	for i, from := range corners {
		l.Line(from, corners[(i+1)%4], 1.4, accent)
	}
	v.maskHandles = [3]geom.Point{center, corners[2], rotatedPoint(center, 0, -dy-14, angle)}
	l.Line(rotatedPoint(center, 0, -dy, angle), v.maskHandles[2], 1, accent)
	for _, at := range v.maskHandles {
		l.Fill(geom.R(at.X-4, at.Y-4, 8, 8), geom.Rad(4), accent)
	}
}

func (v *View) cutoutPointer(p input.Pointer) bool {
	e, d := v.Editor, &v.maskDrag
	item, found := e.Project().Item(e.SelectedID)
	if !found || item.Kind != "" || e.Head < item.Start || e.Head >= item.End() {
		*d = maskGesture{}
		return false
	}
	if p.Kind == input.Press && p.Button == input.ButtonLeft && e.pickID == item.ID && v.Stage.Contains(p.Pos) {
		return v.pickChroma(item, p.Pos)
	}
	if p.Kind == input.Press && p.Button == input.ButtonLeft && !v.maskCanvas.Empty() && v.canvasSelection == item.ID {
		for i, handle := range v.maskHandles {
			if math.Hypot(float64(p.Pos.X-handle.X), float64(p.Pos.Y-handle.Y)) < 10 {
				m := item.Evaluated(float64(e.Head - item.Start)).Mask
				*d = maskGesture{item: item, mask: m, start: p.Pos, handle: i}
				e.Pause()
				return true
			}
		}
	}
	if d.item.ID != item.ID {
		return false
	}
	if p.Kind == input.Cancel {
		*d = maskGesture{}
		e.clearPropertyPreview()
		return true
	}
	if p.Kind != input.Move && p.Kind != input.Release {
		return false
	}
	box, m := v.maskCanvas, d.mask
	if box.Empty() {
		*d = maskGesture{}
		e.clearPropertyPreview()
		return true
	}
	at := float64(e.Head - item.Start)
	rotation := item.Evaluated(at).Motion(e.Head).Rotation
	delta := rotatedPoint(geom.Pt(0, 0), p.Pos.X-d.start.X, p.Pos.Y-d.start.Y, -rotation)
	round := func(n float32) int { return int(math.Round(float64(n))) }
	switch d.handle {
	case 0:
		m.X = max(-100, min(100, m.X+round(delta.X*100/box.W)))
		m.Y = max(-100, min(100, m.Y+round(delta.Y*100/box.H)))
	case 1:
		local := rotatedPoint(geom.Pt(0, 0), delta.X, delta.Y, -float64(m.Rotation))
		m.Width = max(1, min(200, m.Width+round(local.X*200/box.W)))
		m.Height = max(1, min(200, m.Height+round(local.Y*200/box.H)))
	case 2:
		center := v.maskHandles[0]
		angle := func(pt geom.Point) float64 { return math.Atan2(float64(pt.Y-center.Y), float64(pt.X-center.X)) }
		m.Rotation = int(math.Round(math.Remainder(float64(m.Rotation)+(angle(p.Pos)-angle(d.start))*180/math.Pi, 360)))
	}
	if p.Kind == input.Release {
		*d = maskGesture{}
		e.clearPropertyPreview()
		if e.history.SetMaskAt(item.ID, at, m) {
			e.edited()
		}
	} else {
		e.setPropertyPreview(item, item.WithMaskAt(at, m))
	}
	return true
}

func (v *View) pickChroma(item edit.Item, point geom.Point) bool {
	e := v.Editor
	if e.pickImage == nil || v.canvasBox.Empty() {
		return true
	}
	itemAt := item.Evaluated(float64(e.Head - item.Start))
	box := v.canvasBox
	center := box.Center()
	local := rotatedPoint(center, point.X-center.X, point.Y-center.Y, -itemAt.Motion(e.Head).Rotation)
	if !box.Contains(local) {
		return true
	}
	u, w := (local.X-box.X)/box.W, (local.Y-box.Y)/box.H
	if itemAt.Look.FlipX {
		u = 1 - u
	}
	if itemAt.Look.FlipY {
		w = 1 - w
	}
	bounds := e.pickImage.Bounds()
	x := min(bounds.Max.X-1, bounds.Min.X+int(u*float32(bounds.Dx())))
	y := min(bounds.Max.Y-1, bounds.Min.Y+int(w*float32(bounds.Dy())))
	sample := e.pickImage.RGBAAt(x, y)
	if sample.A == 0 {
		return true
	}
	k := item.Chroma
	commit := func() {
		if k != item.Chroma && e.history.SetCutouts(item.ID, item.Mask, k) {
			e.edited()
		}
	}
	if k == (edit.Chroma{}) {
		k.Strength, k.Smooth, k.Spill = 40, 20, 45
	}
	k.Enabled, k.Color = true, uint32(sample.R)<<16|uint32(sample.G)<<8|uint32(sample.B)
	e.pickID, e.pickImage = 0, nil
	if e.history.SetCutouts(item.ID, item.Mask, k) {
		e.edited()
	}
	return true
}

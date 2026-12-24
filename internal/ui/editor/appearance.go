//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"math"
	"runtime"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
)

type appearanceDialog struct {
	id                int
	original          edit.Item
	style             edit.Style
	look              edit.Look
	typography        edit.TextStyle
	speed             int
	label             string
	maxFrames, frames int
}

func (v *View) openDissolve(p edit.Project, id int) {
	v.openTransition(p, id, "")
}

func (v *View) openTransition(p edit.Project, id int, kind string) {
	limit := p.TransitionLimit(id)
	edge, ok := p.Transition(id)
	if !ok {
		edge.Frames = min(15, limit)
	}
	v.transitionUI = appearanceDialog{id: id, frames: edge.Frames, maxFrames: limit, label: kind}
}

func (v *View) number(c *ui.Context, label string, value *int, low, high int) {
	ui.Row(c, func() {
		ui.Text(c, tr(label)).Size(12).Color(secondary)
		ui.Spacer(c)
		f := ui.NewSignal(float64(*value))
		if ui.InputNumber(c, f).Min(float64(low)).Max(float64(high)).Step(1).Precision(0).Size(ui.Small).Width(76).A11yLabel(tr(label)).Changed() {
			*value = min(high, max(low, int(f.Peek())))
			v.formChanged()
		}
	}, layout.Middle())
}

func (v *View) adjustment(c *ui.Context, label string, value *int, low, high int, after ...func()) {
	ui.Row(c, func() {
		ui.Text(c, tr(label)).Size(12).Color(secondary).Ellipsis().Layout(layout.W(92))
		f := ui.NewSignal(float64(*value))
		if ui.Slider(c, f, float64(low), float64(high)).Step(1).A11yLabel(tr(label)+tr("滑块")).Layout(layout.Grow(1), layout.MinW(20)).Changed() {
			*value = int(f.Peek())
			for _, commit := range after {
				commit()
			}
			v.formChanged()
		}
		if ui.InputNumber(c, f).Min(float64(low)).Max(float64(high)).Step(1).Precision(0).Size(ui.Small).Width(65).A11yLabel(tr(label)).Changed() {
			*value = int(f.Peek())
			for _, commit := range after {
				commit()
			}
			v.formChanged()
		}
	}, layout.Middle(), layout.Gap(6))
}

func (v *View) dialogs(c *ui.Context) {
	v.region(c, "update", func() { v.updateDialog(c) }, v.Editor.events.update)
	v.captionShiftDialog(c)
	v.fillerDialog(c)
	d, e := &v.transitionUI, v.Editor
	if d.id != 0 {
		open := ui.NewSignal(true)
		name := presetName(edit.TransitionKinds, d.label)
		label := "转场帧数"
		if d.label == "" {
			label = "叠化帧数"
		}
		m := ui.Modal(c, open, tr(name)).Width(460).Centered().OkText(tr("应用")).CancelText(tr("取消")).Body(func() {
			v.adjustment(c, label, &d.frames, 0, d.maxFrames)
			if d.frames > e.Project().TransitionTail(d.id) {
				ui.Paragraph(c, tr("左侧素材尾帧用完后，转场沿用最后一帧。")).Size(11).Color(secondary)
			}
		})
		if m.Ok() {
			e.SetTransition(d.id, d.frames, d.label)
			d.id = 0
		}
		if !open.Peek() {
			d.id = 0
		}
	}
	v.region(c, "export", func() {
		if field(&v.exportOpen).Get(c) {
			v.exportSettings(c)
		} else {
			v.exportThumbnail = nil
		}
		if e.Exporting() {
			v.exportProgress(c)
		}
	}, e.events.export)
	if field(&v.keysOpen).Get(c) {
		mod, redo, deleteKey := "Ctrl+", "Ctrl+Shift+Z", "Delete"
		if runtime.GOOS == "darwin" {
			mod, redo, deleteKey = "⌘ ", "⇧ ⌘ Z", "⌫"
		}
		ui.Modal(c, field(&v.keysOpen), tr("快捷键")).Width(620).Centered().NoFooter().Body(func() {
			ui.Column(c, func() {
				for _, entry := range [][2]string{
					{"播放 / 暂停", "空格"}, {"分割", mod + "B"}, {"删除播放头左侧", "Q"},
					{"删除播放头右侧", "W"}, {"删除片段", deleteKey}, {"撤销", mod + "Z"},
					{"重做", redo}, {"上一帧 / 下一帧", "← / →"}, {"保存草稿", mod + "S"},
					{"复制片段", mod + "C"}, {"剪切片段", mod + "X"}, {"粘贴片段", mod + "V"},
				} {
					keyValue(c, entry[0], tr(entry[1]))
					rule(c)
				}
			}, layout.Gap(5))
		})
	}
	v.matteDialog(c)
}

func fitRect(r geom.Rect, ratio float32) geom.Rect {
	w, h := min(r.W, r.H*ratio), min(r.H, r.W/ratio)
	return geom.R(r.X+(r.W-w)/2, r.Y+(r.H-h)/2, w, h)
}

type canvasGesture struct {
	id              int
	start           geom.Point
	style, updated  edit.Style
	item            edit.Item
	look            edit.Look
	resize, rotate  bool
	distance, angle float64
	center          geom.Point
}

func rotatedPoint(center geom.Point, x, y float32, angle float64) geom.Point {
	sn, cs := math.Sincos(angle * math.Pi / 180)
	return geom.Pt(center.X+x*float32(cs)-y*float32(sn), center.Y+x*float32(sn)+y*float32(cs))
}

func (v *View) canvas(c *ui.Context) {
	e := v.Editor
	box := ui.Div(c, layout.Grow(1), layout.MinH(0)).Label(tr("画布")).Bg(stageColor).Clip()
	box.Interact(input.CursorPointer)
	for _, p := range c.PointerEvents() {
		v.Dispatch(func() {
			if v.cutoutPointer(p) || v.canvasPointer(p) {
				e.events.frame.Notify()
			}
		})
	}
	if e.Picture == nil && e.PictureSurface == nil {
		box.Style(layout.Center()).Body(func() {
			ui.Text(c, tr("还没有画面")).Size(12).Color(muted)
			ui.Text(c, tr("从左侧添加素材")).Size(12).Color(muted)
		})
	}
	box.Paint(func(list *paint.List, r geom.Rect) {
		v.canvasRect = r
		v.canvasBox, v.canvasRotate = geom.Rect{}, geom.Rect{}
		v.maskCanvas = geom.Rect{}
		v.canvasSelection = 0
		r = geom.R(r.X+14, r.Y+14, max(0, r.W-28), max(0, r.H-28))
		if e.Picture == nil && e.PictureSurface == nil {
			v.Stage, v.canvasBox = geom.Rect{}, geom.Rect{}
			w, h := e.Project().Ratio.Dimensions(1080)
			empty := fitRect(r, float32(w)/float32(h))
			list.Fill(empty, geom.Radii{}, uiColor(0))
			list.Stroke(empty, geom.Radii{}, 1, line)
			return
		}
		var size image.Point
		if e.PictureSurface != nil {
			size = e.PictureSurface.Size()
		} else {
			size = e.Picture.Rect.Size()
		}
		ratio := float32(size.X) / float32(size.Y)
		v.Stage = fitRect(r, ratio)
		w, h := v.Stage.W, v.Stage.H
		if s := e.PictureSurface; s != nil {
			list.External(s.Texture(v.Stage, e.pictureGen))
		} else {
			list.DrawImage(e.Picture, v.Stage, geom.Radii{})
		}
		v.LastDrawnSeq = e.PictureSeq
		e.tracePreviewDraw(e.shownPreviewPath)
		project := e.Project()
		item, ok := project.Item(e.SelectedID)
		if !ok || project.Track(item.Track).Hidden || item.Kind == edit.MusicItem || item.Kind == edit.EffectItem || e.Head < item.Start || e.Head >= item.End() {
			return
		}
		if e.propertyPreview.before == item {
			item = e.propertyPreview.after
		}
		item = item.Evaluated(float64(e.Head - item.Start))
		if v.canvasDrag.id == item.ID {
			item.Style = v.canvasDrag.updated
			item.Look = v.canvasDrag.look
		}
		s, motion := item.Appearance(), item.Motion(e.Head)
		rw, rh := w, h
		switch item.Kind {
		case edit.TextItem:
			rw, rh = w*.4, h*.13
		case edit.StickerItem:
			rw, rh = min(w, h)*.2, min(w, h)*.2
			if visual := e.Visuals[item.Asset]; visual != nil && len(visual.Thumbs) != 0 {
				thumb := visual.Thumbs[0].Bounds()
				unit := w / float32(size.X)
				rw, rh = float32(thumb.Dx())*unit, float32(thumb.Dy())*unit
			}
		}
		scale := float32(float64(s.Scale) / 100 * motion.Scale)
		rw, rh = rw*scale, rh*scale
		x := v.Stage.X + w*(.5+float32(float64(s.X)/100+motion.X))
		y := v.Stage.Y + h*(.5+float32(float64(s.Y)/100+motion.Y))
		v.canvasBox = geom.R(x-rw/2, y-rh/2, rw, rh)
		b := v.canvasBox
		if b.W < 2 || b.H < 2 {
			return
		}
		v.canvasSelection = item.ID
		center := b.Center()
		angle := motion.Rotation
		dx, dy := b.W/2-1, b.H/2-1
		corners := [4]geom.Point{
			rotatedPoint(center, -dx, -dy, angle), rotatedPoint(center, dx, -dy, angle),
			rotatedPoint(center, dx, dy, angle), rotatedPoint(center, -dx, dy, angle),
		}
		for i, pt := range corners {
			list.Line(pt, corners[(i+1)%len(corners)], 1.5, foreground)
		}
		for _, pt := range []geom.Point{corners[0], corners[2]} {
			list.Fill(geom.R(pt.X-3, pt.Y-3, 6, 6), geom.Rad(1), foreground)
		}
		edge := rotatedPoint(center, 0, -dy, angle)
		handle := rotatedPoint(center, 0, -dy-12, angle)
		handle.X = max(v.canvasRect.X+7, min(v.canvasRect.Right()-7, handle.X))
		handle.Y = max(v.canvasRect.Y+7, min(v.canvasRect.Bottom()-7, handle.Y))
		v.canvasRotate = geom.R(handle.X-8, handle.Y-8, 16, 16)
		list.Line(edge, handle, 1, foreground)
		list.Fill(geom.R(handle.X-5, handle.Y-5, 10, 10), geom.Rad(5), accent)
		v.paintMask(list, b, item, angle)
	})
}

func (v *View) canvasPointer(p input.Pointer) bool {
	e, d := v.Editor, &v.canvasDrag
	onRotate := !v.canvasRotate.Empty() && v.canvasRotate.Contains(p.Pos)
	if p.Kind == input.Press && p.Button == input.ButtonLeft && v.canvasSelection == e.SelectedID && (onRotate || v.canvasBox.Contains(p.Pos)) {
		item, ok := e.Project().Item(e.SelectedID)
		if !ok {
			return false
		}
		evaluated := item.Evaluated(float64(e.Head - item.Start))
		s := evaluated.Appearance()
		b := v.canvasBox
		center := b.Center()
		local := rotatedPoint(center, p.Pos.X-center.X, p.Pos.Y-center.Y, -evaluated.Motion(e.Head).Rotation)
		top := math.Hypot(float64(local.X-b.X), float64(local.Y-b.Y)) < 14
		bottom := math.Hypot(float64(b.Right()-local.X), float64(b.Bottom()-local.Y)) < 14
		x, y := float64(p.Pos.X-center.X), float64(p.Pos.Y-center.Y)
		*d = canvasGesture{id: item.ID, start: p.Pos, style: s, updated: s, item: item, look: evaluated.Look,
			rotate: onRotate, resize: top || bottom, center: center, angle: math.Atan2(y, x), distance: max(1, math.Hypot(x, y))}
		e.Pause()
		return true
	}
	if d.id == 0 {
		return false
	}
	if p.Kind == input.Cancel {
		*d = canvasGesture{}
		e.clearPropertyPreview()
		return true
	}
	if p.Kind != input.Move && p.Kind != input.Release {
		return false
	}
	d.updated = d.style
	if d.rotate {
		angle := math.Atan2(float64(p.Pos.Y-d.center.Y), float64(p.Pos.X-d.center.X))
		delta := math.Remainder((angle-d.angle)*180/math.Pi, 360)
		base := d.item.ValueAt(edit.KeyRotation, float64(e.Head-d.item.Start))
		d.look.Rotation = math.Remainder(base+delta, 360)
	} else if d.resize {
		xx := v.Stage.X + v.Stage.W*(.5+float32(d.style.X)/100)
		yy := v.Stage.Y + v.Stage.H*(.5+float32(d.style.Y)/100)
		f := math.Hypot(float64(p.Pos.X-xx), float64(p.Pos.Y-yy)) / d.distance
		d.updated.Scale = max(10, min(400, int(math.Round(float64(d.style.Scale)*f))))
	} else {
		d.updated.X = max(-200, min(200, d.style.X+int(math.Round(100*float64(p.Pos.X-d.start.X)/float64(v.Stage.W)))))
		d.updated.Y = max(-200, min(200, d.style.Y+int(math.Round(100*float64(p.Pos.Y-d.start.Y)/float64(v.Stage.H)))))
	}
	if p.Kind == input.Release {
		item, s, look := d.item, d.updated, d.look
		*d = canvasGesture{}
		e.clearPropertyPreview()
		if e.history.SetTransformAt(item.ID, float64(e.Head-item.Start), s, look.Rotation) {
			e.edited()
		}
	} else {
		e.setPropertyPreview(d.item, d.item.WithTransformAt(float64(e.Head-d.item.Start), d.updated, d.look.Rotation))
	}
	return true
}

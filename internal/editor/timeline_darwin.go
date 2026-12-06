//go:build darwin && cgo

package editor

import (
	"fmt"
	"image/color"
	"math"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/text"

	"yijian/internal/edit"
)

const rulerHeight, laneHeight, laneLabel = 20, 42, 58

type gesture struct {
	item            edit.Item
	mode            uint8
	start           geom.Point
	at, lane, guide int
	moved           bool
}

const (
	scrub uint8 = iota + 1
	move
	trimLeft
	trimRight
)

type trackView struct {
	rect          geom.Rect
	scale, offset float64
	drag          gesture
}

func (t *trackView) origin() float64          { return float64(t.rect.X) + laneLabel }
func (t *trackView) timeAt(x float32) float64 { return (float64(x)-t.origin())/t.scale + t.offset }
func (t *trackView) x(frame int) float32 {
	return float32(t.origin() + (float64(frame)-t.offset)*t.scale)
}
func (t *trackView) trackAt(y float32) int {
	return int(math.Floor(float64(y-t.rect.Y-rulerHeight) / laneHeight))
}
func (t *trackView) frame(x float32) int {
	return max(0, min(edit.MaxFrames, int(math.Round(t.timeAt(x)))))
}

func (v *View) trackCanvas(c *ui.Context, p edit.Project) {
	e, t := v.Editor, &v.timelineUI
	if t.scale == 0 {
		t.scale = 2
	}
	b := ui.Div(c, layout.H(rulerHeight+laneHeight*float32(max(1, p.Lanes)))).Bg(stageColor).Clip().Label("时间线").A11yKeyboard()
	b.Focusable(input.CursorPointer)
	if dx, dy, ok := c.WheelFor(b.ID()); ok {
		pt, _ := c.Pointer()
		if t.rect.Contains(pt) && float64(pt.X) >= t.origin() {
			if dy != 0 {
				at := t.timeAt(pt.X)
				t.scale = max(.025, min(12, t.scale*math.Exp(-float64(dy)*.007)))
				t.offset = at - (float64(pt.X)-t.origin())/t.scale
			}
			t.offset = max(-float64(t.rect.W)/t.scale, min(float64(edit.MaxFrames), t.offset+float64(dx)/t.scale))
			c.Invalidate()
		}
	}
	if t.rect.W > 0 {
		for _, ev := range c.PointerEvents() {
			if v.trackPointer(p, ev) {
				if ev.Kind == input.Press {
					c.SetFocus(b.ID())
				}
				c.Invalidate()
			}
		}
	}
	for _, ev := range c.KeysFor(b.ID()) {
		if ev.Down && ev.Mods == 0 {
			switch ev.Key {
			case input.KeyQ:
				e.CutEdge(true)
			case input.KeyW:
				e.CutEdge(false)
			case input.KeyEscape:
				t.drag = gesture{}
			}
			c.Invalidate()
		}
	}
	style := c.TextStyle(11, text.Regular)
	b.Paint(func(l *paint.List, r geom.Rect) { t.rect = r; v.paintTracks(l, r, e.Project(), style) })
}

func (v *View) trackPointer(p edit.Project, ev input.Pointer) bool {
	t, e := &v.timelineUI, v.Editor
	d := &t.drag
	if ev.Kind == input.Press && ev.Button == input.ButtonLeft && t.rect.Contains(ev.Pos) && float64(ev.Pos.X) >= t.origin() {
		frame, lane := t.frame(ev.Pos.X), t.trackAt(ev.Pos.Y)
		c, ok := p.Hit(lane, int(math.Floor(t.timeAt(ev.Pos.X))))
		if !ok && lane >= 0 {
			// The right handle remains reachable on the excluded boundary.
			left, hit := p.Hit(lane, frame-1)
			if hit && math.Abs(float64(t.x(left.End())-ev.Pos.X)) <= 5 {
				c, ok = left, true
			}
		}
		*d = gesture{item: c, start: ev.Pos, guide: -1}
		if !ok {
			d.mode = scrub
			v.scrub(p, frame)
		} else {
			e.Pause()
			e.Select(c.ID)
			d.mode, d.at, d.lane = move, c.Start, c.Track
			width := t.x(c.End()) - t.x(c.Start)
			handle := min(float32(7), width/3)
			if ev.Pos.X-t.x(c.Start) < handle {
				d.mode = trimLeft
				d.at = c.Start
			} else if t.x(c.End())-ev.Pos.X < handle {
				d.mode = trimRight
				d.at = c.End()
			}
		}
		return true
	}
	if d.mode == 0 {
		return false
	}
	if ev.Kind == input.Cancel {
		*d = gesture{}
		return true
	}
	if ev.Kind != input.Move && ev.Kind != input.Release {
		return false
	}
	if d.mode == scrub {
		v.scrub(p, t.frame(ev.Pos.X))
	} else {
		d.moved = d.moved || math.Hypot(float64(ev.Pos.X-d.start.X), float64(ev.Pos.Y-d.start.Y)) >= 3
		if d.moved {
			v.previewGesture(p, ev.Pos)
		}
	}
	if ev.Kind == input.Release {
		if d.moved {
			switch d.mode {
			case move:
				e.MoveClip(d.item.ID, d.lane, d.at)
			case trimLeft, trimRight:
				e.TrimClip(d.item.ID, d.mode == trimLeft, d.at)
			}
		}
		*d = gesture{}
	}
	return true
}

func (v *View) scrub(p edit.Project, frame int) {
	if !v.snapOff {
		frame, _ = p.Snap(0, -edit.MaxFrames, frame, frame, 8/v.timelineUI.scale)
	}
	if frame != v.Editor.Head {
		v.Editor.Seek(frame)
	}
}

func (v *View) previewGesture(p edit.Project, pos geom.Point) {
	t, d := &v.timelineUI, &v.timelineUI.drag
	delta := int(math.Round(float64(pos.X-d.start.X) / t.scale))
	start := d.item.Start
	if d.mode == trimRight {
		start = d.item.End()
	}
	d.at = max(0, min(edit.MaxFrames, start+delta))
	d.guide = -1
	if d.mode == move {
		d.lane = max(0, min(t.trackAt(pos.Y), p.Lanes-1))
	}
	if !v.snapOff {
		end := d.at
		if d.mode == move {
			end += d.item.Duration
		}
		if at, ok := p.Snap(d.item.ID, v.Editor.Head, d.at, end, 8/t.scale); ok {
			d.guide = at
			if math.Abs(float64(at-d.at)) > 0 && d.mode == move {
				// Point the guide at whichever edge actually snapped.
				_, left := p.Snap(d.item.ID, v.Editor.Head, at, at, 0)
				if !left {
					d.guide = at + d.item.Duration
				}
			}
			d.at = at
		}
	}
}

func (v *View) paintTracks(l *paint.List, r geom.Rect, p edit.Project, style text.Style) {
	t := &v.timelineUI
	base := float32(t.origin())
	l.Fill(geom.R(r.X, r.Y, r.W, rulerHeight), geom.Radii{}, panel)
	marks := color.NRGBA{R: 94, G: 101, B: 114, A: 255}
	step := 1
	for float64(step)*t.scale < 12 {
		step *= 2
	}
	first := max(0, int(t.offset)/step*step)
	last := min(edit.MaxFrames, int(t.timeAt(r.Right())))
	major := step * 8
	for f := first; f <= last; f += step {
		x := t.x(f)
		if x < base {
			continue
		}
		height := float32(4)
		if f%major == 0 {
			height = 8
			label := fmt.Sprintf("%02d:%02d", f/(edit.FPS*60), f/edit.FPS%60)
			if major < edit.FPS {
				label = fmt.Sprintf("%d:%02d帧", f/edit.FPS, f%edit.FPS)
			}
			if x+60 < r.Right() {
				l.Glyphs(geom.Pt(x+3, r.Y+1), text.Shape(label, style, text.Options{}).Glyphs, marks)
			}
		}
		l.Line(geom.Pt(x, r.Y+rulerHeight-height), geom.Pt(x, r.Y+rulerHeight), 1, marks)
	}
	for i := range max(1, p.Lanes) {
		y := r.Y + rulerHeight + laneHeight*float32(i)
		l.Fill(geom.R(r.X, y, laneLabel-2, laneHeight-2), geom.Radii{}, panel)
		label := "主轨"
		if i > 0 {
			label = fmt.Sprintf("副轨 %d", i)
		}
		l.Glyphs(geom.Pt(r.X+6, y+11), text.Shape(label, style, text.Options{}).Glyphs,
			color.NRGBA{R: 202, G: 206, B: 211, A: 255})
		l.Line(geom.Pt(base, y), geom.Pt(r.Right(), y), 1, panel)
	}
	l.Clip(geom.R(base, r.Y+rulerHeight, max(0, r.Right()-base), r.H-rulerHeight), geom.Radii{})
	for _, clip := range p.Items {
		if v.timelineUI.drag.moved && v.timelineUI.drag.item.ID == clip.ID {
			d := t.drag
			switch d.mode {
			case move:
				clip.Track, clip.Start = d.lane, d.at
			case trimLeft:
				clip.Duration = max(1, clip.End()-d.at)
				clip.Start = d.at
			case trimRight:
				clip.Duration = max(1, d.at-clip.Start)
			}
		}
		if clip.End() < first || clip.Start > last {
			continue
		}
		v.paintClip(l, r, p, clip, style)
	}
	l.Pop()
	if head := t.x(v.Editor.Head); head >= base && head <= r.Right() {
		l.Line(geom.Pt(head, r.Y), geom.Pt(head, r.Bottom()), 2, accent)
	}
	if d := t.drag; d.moved && d.guide >= 0 {
		x := t.x(d.guide)
		l.Line(geom.Pt(x, r.Y), geom.Pt(x, r.Bottom()), 1, color.NRGBA{R: 103, G: 216, B: 179, A: 255})
	}
}

func (v *View) paintClip(l *paint.List, r geom.Rect, p edit.Project, c edit.Item, style text.Style) {
	t := &v.timelineUI
	x, y := t.x(c.Start), r.Y+rulerHeight+float32(c.Track)*laneHeight+2
	w := max(1, t.x(c.End())-x-2)
	box := geom.R(x, y, w, laneHeight-4)
	bg := track
	if c.Frozen {
		bg = color.NRGBA{R: 46, G: 73, B: 85, A: 255}
	}
	if c.ID == v.Editor.SelectedID {
		bg = selection
	}
	l.Fill(box, geom.Rad(3), bg)
	l.Clip(box, geom.Rad(3))
	if data := v.Editor.Visuals[c.Asset]; data != nil {
		a, _ := p.Asset(c.Asset)
		n := min(8, max(1, int(w/58)))
		for i := range n {
			src := c.In
			if !c.Frozen {
				src += c.Duration * (2*i + 1) / (2 * n)
			}
			if len(data.Thumbs) > 0 {
				idx := min(len(data.Thumbs)-1, src*len(data.Thumbs)/a.Frames)
				l.DrawImage(data.Thumbs[idx], geom.R(x+float32(i)*w/float32(n), y, w/float32(n), 25), geom.Radii{})
			}
		}
		if len(data.Wave) > 0 && !c.Frozen {
			left, right := max(x, float32(t.origin())), min(x+w, r.Right())
			for px := left; px < right; px += 3 {
				at := c.In + int(float64((px-x)/w)*float64(c.Duration))
				h := max(1, min(11, data.Wave[min(len(data.Wave)-1, at*len(data.Wave)/a.Frames)]*36))
				l.Line(geom.Pt(px, y+34-h/2), geom.Pt(px, y+34+h/2), 1, color.NRGBA{R: 130, G: 203, B: 193, A: 255})
			}
		}
	}
	if c.ID == v.Editor.SelectedID {
		for _, px := range []float32{x + 2, x + w - 2} {
			l.Line(geom.Pt(px, y+7), geom.Pt(px, y+31), 2, accent)
		}
	}
	kind := map[edit.ItemKind]string{edit.TextItem: "文字", edit.StickerItem: "贴纸", edit.MusicItem: "配乐"}[c.Kind]
	if kind != "" && w >= 30 {
		col := color.NRGBA{R: 239, G: 241, B: 246, A: 255}
		l.Glyphs(geom.Pt(x+6, y+5), text.Shape(kind, style, text.Options{}).Glyphs, col)
	}
	if edge, ok := p.Transition(c.ID); ok {
		width := min(w, max(1, t.x(c.Start+edge.Frames)-x))
		col := color.NRGBA{R: 240, G: 180, B: 60, A: 230}
		l.Fill(geom.R(x, y, width, 4), geom.Radii{}, col)
	}
	l.Pop()
}

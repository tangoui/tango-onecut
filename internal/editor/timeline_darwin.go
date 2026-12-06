//go:build darwin && cgo

package editor

import (
	"fmt"
	"image/color"
	"math"
	"strconv"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/text"

	"yijian/internal/edit"
)

const rulerHeight, laneHeight, laneLabel = 28, 52, 156

var (
	laneBackground = uiColor(0x16191e)
	mainBackground = uiColor(0x191d23)
	videoClip      = uiColor(0x2a676b)
	pipClip        = uiColor(0x2b5585)
	audioClip      = uiColor(0x386739)
	textClip       = uiColor(0x634a91)
	stickerClip    = uiColor(0x93592b)
)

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

func (v *View) timeline(c *ui.Context, p edit.Project, height float32) {
	e, t := v.Editor, &v.timelineUI
	if t.scale == 0 {
		t.scale = 1.2
	}
	a, selected := p.Item(e.SelectedID)
	ui.Row(c, func() {
		tool(c, "撤销", lucide.Undo2, !e.CanUndo(), toolGhost, e.Undo)
		tool(c, "重做", lucide.Redo2, !e.CanRedo(), toolGhost, e.Redo)
		toolRule(c)
		tool(c, "分割", lucide.Scissors, !selected, toolGhost, e.Split)
		tool(c, "删除播放头左侧", lucide.PanelLeftClose, !selected, toolGhost, func() { e.CutEdge(true) })
		tool(c, "删除播放头右侧", lucide.PanelRightClose, !selected, toolGhost, func() { e.CutEdge(false) })
		tool(c, "删除", lucide.Trash2, !selected, toolGhost, e.Delete)
		tool(c, "定格", lucide.Snowflake, !selected || a.Frozen || a.Kind != "", toolGhost, e.Freeze)
		tool(c, "叠化", lucide.Blend, !selected || p.TransitionLimit(a.ID) < 2, toolGhost, func() { v.openDissolve(p, a.ID) })
		toolRule(c)
		canAI := selected && !a.Frozen && a.Kind == "" && e.aiJob == nil
		aiTool(c, "时间线识别字幕", "识别字幕", lucide.Subtitles, !canAI, func() { v.startAI(aiSubtitle) })
		aiTool(c, "去停顿", "去停顿", lucide.AudioLines, !canAI, func() { v.startAI(aiSilence) })
		ui.Spacer(c)
		magnet, snap := toolGhost, toolGhost
		if p.Magnet {
			magnet = toolSelected
		}
		if !v.snapOff {
			snap = toolSelected
		}
		tool(c, "主轨磁吸", lucide.Magnet, false, magnet, func() { e.SetMagnet(!p.Magnet) })
		tool(c, "吸附", lucide.MoveHorizontal, false, snap, func() { v.snapOff = !v.snapOff })
		tool(c, "增轨", lucide.Layers, p.Lanes >= edit.MaxLanes, toolGhost, e.AddLane)
		toolRule(c)
		tool(c, "缩小", lucide.ZoomOut, false, toolGhost, func() { v.zoom(t.scale / 1.4) })
		value := math.Log(t.scale)
		if ui.Slider(c, &value, math.Log(.025), math.Log(12)).Step(.025).A11yLabel("时间线缩放").Layout(layout.W(104)).Changed() {
			v.zoom(math.Exp(value))
		}
		tool(c, "放大", lucide.ZoomIn, false, toolGhost, func() { v.zoom(t.scale * 1.4) })
		tool(c, "适应窗口", lucide.Expand, false, toolGhost, func() {
			t.scale = max(.025, min(12, float64(max(1, t.rect.W-laneLabel-24))/float64(max(150, e.Length))))
			t.offset = 0
		})
	}, layout.H(39), layout.Middle(), layout.PadVH(0, 8), layout.Gap(2))
	rule(c)
	ui.Scroll(c, func() { v.trackCanvas(c, p, height) }, layout.H(height))
}

func aiTool(c *ui.Context, name, label string, glyph *icon.Icon, disabled bool, action func()) {
	actionBox(c, name, disabled, toolGhost, func(ink color.NRGBA) {
		glyphColor := accent
		if disabled {
			glyphColor = muted
		}
		ui.Icon(c, glyph).Size(15).Color(glyphColor)
		ui.Text(c, label).Size(12).Strong().Color(ink)
	}, action, layout.Dir(layout.Row), layout.H(28), layout.PadVH(0, 8), layout.Middle(), layout.Gap(5))
}

func toolRule(c *ui.Context) {
	ui.Div(c, layout.Size(1, 18)).Bg(lineStrong)
}

func (v *View) zoom(scale float64) {
	t := &v.timelineUI
	anchor := float64(v.Editor.Head)
	x := (anchor - t.offset) * t.scale
	t.scale = max(.025, min(12, scale))
	t.offset = max(0, anchor-x/t.scale)
}

func (v *View) trackCanvas(c *ui.Context, p edit.Project, height float32) {
	e, t := v.Editor, &v.timelineUI
	rows := max(1, p.Lanes)
	if len(p.Captions) > 0 {
		rows++
	}
	b := ui.Div(c, layout.H(max(height, rulerHeight+laneHeight*float32(rows)))).Bg(panel).Clip().
		Label("时间线").Semantics(a11y.RoleSlider, "播放头").A11y(func(node *a11y.Node) {
		node.HasRange = true
		node.ValueNow, node.ValueMax, node.Step = float64(e.Head), float64(max(0, e.Length-1)), 1
		node.Actions |= a11y.SetValue | a11y.Increment | a11y.Decrement
	})
	b.Focusable(input.CursorPointer)
	if act, arg, ok := c.A11yAction(b.ID()); ok {
		switch act {
		case a11y.SetValue:
			if n, err := strconv.Atoi(arg); err == nil {
				e.Seek(n)
			}
		case a11y.Increment:
			e.Seek(e.Head + 1)
		case a11y.Decrement:
			e.Seek(e.Head - 1)
		}
		c.Invalidate()
	}
	if dx, dy, ok := c.WheelFor(b.ID()); ok {
		pt, _ := c.Pointer()
		if t.rect.Contains(pt) && float64(pt.X) >= t.origin() {
			if dy != 0 && rulerHeight > pt.Y-t.rect.Y {
				at := t.timeAt(pt.X)
				t.scale = max(.025, min(12, t.scale*math.Exp(-float64(dy)*.007)))
				t.offset = at - (float64(pt.X)-t.origin())/t.scale
			}
			t.offset = max(0, min(float64(edit.MaxFrames), t.offset+float64(dx)/t.scale))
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
				e.Select(0)
				v.captionEdit = nil
			}
			c.Invalidate()
		}
	}
	style := c.TextStyle(11, text.Regular)
	style.FontFamily = "JetBrains Mono, Menlo"
	b.Paint(func(l *paint.List, r geom.Rect) { t.rect = r; v.paintTracks(l, r, e.Project(), style) })
}

func (v *View) trackPointer(p edit.Project, ev input.Pointer) bool {
	t, e := &v.timelineUI, v.Editor
	d := &t.drag
	if ev.Kind == input.Press && ev.Button == input.ButtonLeft && t.rect.Contains(ev.Pos) && float64(ev.Pos.X) >= t.origin() {
		frame, lane := t.frame(ev.Pos.X), t.trackAt(ev.Pos.Y)
		v.captionEdit = nil
		if lane == p.Lanes && len(p.Captions) > 0 {
			for i, caption := range p.Captions {
				if frame >= caption.Start && frame < caption.End {
					e.Seek(frame)
					v.selectCaption(i, caption)
					return true
				}
			}
		}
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
			if lane >= 0 {
				e.Select(0)
			}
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
	l.Glyphs(geom.Pt(r.X+10, r.Y+7), text.Shape(timecode(v.Editor.Head), style, text.Options{}).Glyphs, muted)
	major := 18000
	for _, interval := range []int{5, 10, 15, 30, 60, 150, 300, 450, 900, 1800, 3600, 9000} {
		if float64(interval)*t.scale >= 74 {
			major = interval
			break
		}
	}
	step := max(1, major/5)
	first := max(0, int(t.offset)/step*step)
	last := min(edit.MaxFrames, int(t.timeAt(r.Right())))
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
				l.Glyphs(geom.Pt(x+4, r.Y+4), text.Shape(label, style, text.Options{}).Glyphs, muted)
			}
		}
		l.Line(geom.Pt(x, r.Y+rulerHeight-height), geom.Pt(x, r.Y+rulerHeight), 1, muted)
	}
	rows := max(1, p.Lanes)
	if len(p.Captions) > 0 {
		rows++
	}
	headStyle := style
	headStyle.FontFamily = "Manrope, PingFang SC"
	for i := range rows {
		y := r.Y + rulerHeight + laneHeight*float32(i)
		label, glyph, ink := laneInfo(p, i)
		bg := laneBackground
		if i == 0 {
			bg = mainBackground
		}
		l.Fill(geom.R(base, y, max(0, r.Right()-base), laneHeight), geom.Radii{}, bg)
		drawGlyph(l, glyph, r.X+10, y+19, 14, ink)
		l.Glyphs(geom.Pt(r.X+32, y+18), text.Shape(label, headStyle, text.Options{}).Glyphs, ink)
		l.Line(geom.Pt(r.X, y), geom.Pt(r.Right(), y), 1, line)
	}
	l.Line(geom.Pt(base, r.Y), geom.Pt(base, r.Bottom()), 1, line)
	l.Clip(geom.R(base, r.Y+rulerHeight, max(0, r.Right()-base), r.H-rulerHeight), geom.Radii{})
	if p.MainLength() == 0 {
		box := geom.R(base+8, r.Y+rulerHeight+6, max(0, r.Right()-base-16), laneHeight-12)
		l.StrokeDashed(box, geom.Rad(6), 1, lineStrong, []float32{4, 4})
		drawGlyph(l, lucide.Plus, box.X+12, box.Y+12, 15, muted)
		l.Glyphs(geom.Pt(box.X+34, box.Y+11), text.Shape("在左侧导入视频，开始剪辑", headStyle, text.Options{}).Glyphs, muted)
	}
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
		v.paintClip(l, r, p, clip, headStyle)
	}
	for _, caption := range p.Captions {
		if caption.End < first || caption.Start > last {
			continue
		}
		x, y := t.x(caption.Start), r.Y+rulerHeight+float32(p.Lanes)*laneHeight+3
		b := geom.R(x, y, max(2, t.x(caption.End)-x-1), laneHeight-6)
		l.Fill(b, geom.Rad(5), textClip)
		l.Clip(b, geom.Rad(5))
		l.Glyphs(geom.Pt(x+7, y+8), text.Shape(caption.Text, headStyle, text.Options{}).Glyphs, foreground)
		l.Pop()
		if v.captionEdit != nil && v.captionEdit.index >= 0 && v.captionEdit.original == caption {
			l.Stroke(b, geom.Rad(5), 2, foreground)
		}
	}
	l.Pop()
	if head := t.x(v.Editor.Head); head >= base && head <= r.Right() {
		l.Line(geom.Pt(head, r.Y+12), geom.Pt(head, r.Bottom()), 1, accent)
		l.Fill(geom.R(max(base, head-5), r.Y+3, 10, 11), geom.Rad(2), accent)
	}
	if d := t.drag; d.moved && d.guide >= 0 {
		x := t.x(d.guide)
		l.Line(geom.Pt(x, r.Y), geom.Pt(x, r.Bottom()), 1, snapColor)
	}
}

func laneInfo(p edit.Project, index int) (string, *icon.Icon, color.NRGBA) {
	if index == 0 {
		return "主轨", lucide.Film, accent
	}
	if index == p.Lanes {
		return "字幕", lucide.Subtitles, secondary
	}
	var kind edit.ItemKind
	found := false
	for _, item := range p.Items {
		if item.Track == index {
			if found && item.Kind != kind {
				return fmt.Sprintf("副轨 %d", index), lucide.Layers, secondary
			}
			kind, found = item.Kind, true
		}
	}
	if found {
		switch kind {
		case edit.TextItem:
			return "文本", lucide.Type, secondary
		case edit.StickerItem:
			return "贴纸", lucide.Sticker, secondary
		case edit.MusicItem:
			return "音频", lucide.Music, secondary
		default:
			return "画中画", lucide.Film, secondary
		}
	}
	return fmt.Sprintf("副轨 %d", index), lucide.Layers, muted
}

func (v *View) paintClip(l *paint.List, r geom.Rect, p edit.Project, c edit.Item, style text.Style) {
	t := &v.timelineUI
	x, y := t.x(c.Start), r.Y+rulerHeight+float32(c.Track)*laneHeight+3
	w := max(2, t.x(c.End())-x-1)
	box := geom.R(x, y, w, laneHeight-6)
	bg := videoClip
	switch c.Kind {
	case edit.TextItem:
		bg = textClip
	case edit.StickerItem:
		bg = stickerClip
	case edit.MusicItem:
		bg = audioClip
	default:
		if c.Track > 0 {
			bg = pipClip
		}
	}
	l.Fill(box, geom.Rad(5), bg)
	l.Clip(box, geom.Rad(5))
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
				l.DrawImage(data.Thumbs[idx], geom.R(x+float32(i)*w/float32(n), y, w/float32(n), box.H-14), geom.Radii{})
			}
		}
		if len(data.Wave) > 0 && !c.Frozen {
			l.Fill(geom.R(x, box.Bottom()-14, w, 14), geom.Radii{}, shade)
			left, right := max(x, float32(t.origin())), min(x+w, r.Right())
			for px := left; px < right; px += 3 {
				at := c.In + int(float64((px-x)/w)*float64(c.Duration))
				h := max(1, min(11, data.Wave[min(len(data.Wave)-1, at*len(data.Wave)/a.Frames)]*36))
				center := box.Bottom() - 7
				l.Line(geom.Pt(px, center-h/2), geom.Pt(px, center+h/2), 1, uiColor(0x89c9bc))
			}
		}
	}
	if w >= 28 {
		l.Fill(geom.R(x, y, w, 16), geom.Radii{}, shade)
		label := itemName(p, c)
		if c.Frozen {
			label = "定格 · " + label
		}
		labelWidth := w - 12
		if w >= 128 {
			labelWidth -= 52
			dur := fmt.Sprintf("%.1fs", float64(c.Duration)/edit.FPS)
			l.Glyphs(geom.Pt(box.Right()-43, y+1), text.Shape(dur, style, text.Options{}).Glyphs, foreground)
		}
		l.Clip(geom.R(x+6, y, labelWidth, 16), geom.Radii{})
		l.Glyphs(geom.Pt(x+6, y+1), text.Shape(label, style, text.Options{}).Glyphs, foreground)
		l.Pop()
	}
	l.Pop()
	if c.ID == v.Editor.SelectedID {
		l.Stroke(box, geom.Rad(5), 1.5, foreground)
		for _, px := range []float32{x + 2, x + w - 4} {
			l.Fill(geom.R(px, y+14, 2, box.H-28), geom.Rad(1), foreground)
		}
	}
	if _, ok := p.Transition(c.ID); ok {
		drawGlyph(l, lucide.Diamond, x-7, y+(box.H-14)/2, 14, foreground)
	}
}

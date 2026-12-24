//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image/color"
	"math"
	"slices"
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

	"onecut/internal/core/edit"
)

const rulerHeight, laneHeight, laneLabel = 28, 52, 156
const newLaneHeight = 32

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
	err             error
}

const (
	scrub uint8 = iota + 1
	move
	trimLeft
	trimRight
)

type trackView struct {
	rect, viewport geom.Rect
	scale, offset  float64
	drag           gesture
	drop           dropMarker
	hover          geom.Point
	hoverIn        bool
}

func trackRows(p edit.Project) int {
	rows := p.Lanes
	if len(p.Captions) > 0 || p.Track(edit.CaptionTrack) != (edit.TrackState{}) {
		rows++
	}
	if len(p.Lyrics) > 0 || p.Track(edit.LyricsTrack) != (edit.TrackState{}) {
		rows++
	}
	return rows
}

func tracksInDisplayOrder(p edit.Project) []int {
	tracks := make([]int, 0, trackRows(p))
	var effect [edit.MaxLanes]bool
	for _, c := range p.Items {
		if c.Kind == edit.EffectItem {
			effect[c.Track] = true
		}
	}
	for track := p.Lanes - 1; track > 0; track-- {
		if effect[track] {
			tracks = append(tracks, track)
		}
	}
	for track := range p.Lanes {
		if !effect[track] {
			tracks = append(tracks, track)
		}
	}
	if len(p.Captions) > 0 || p.Track(edit.CaptionTrack) != (edit.TrackState{}) {
		tracks = append(tracks, edit.CaptionTrack)
	}
	if len(p.Lyrics) > 0 || p.Track(edit.LyricsTrack) != (edit.TrackState{}) {
		tracks = append(tracks, edit.LyricsTrack)
	}
	return tracks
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
		v.tool(c, tr("撤销"), lucide.Undo2, !e.CanUndo(), toolGhost, e.Undo)
		v.tool(c, tr("重做"), lucide.Redo2, !e.CanRedo(), toolGhost, e.Redo)
		toolRule(c)
		v.tool(c, tr("分割"), lucide.Scissors, !selected, toolGhost, e.Split)
		v.tool(c, tr("删除播放头左侧"), lucide.PanelLeftClose, !selected, toolGhost, func() { e.CutEdge(true) })
		v.tool(c, tr("删除播放头右侧"), lucide.PanelRightClose, !selected, toolGhost, func() { e.CutEdge(false) })
		v.tool(c, tr("删除"), lucide.Trash2, !selected, toolGhost, e.Delete)
		v.timelineClipboard(c, a, selected)
		v.tool(c, tr("定格"), lucide.Snowflake, !selected || a.Frozen || a.Kind != "", toolGhost, e.Freeze)
		v.tool(c, tr("叠化"), lucide.Blend, !selected || p.TransitionLimit(a.ID) < 2, toolGhost, func() { v.openDissolve(p, a.ID) })
		toolRule(c)
		canAI := selected && !a.Frozen && a.Kind == "" && e.aiJob == nil
		v.aiTool(c, "时间线识别字幕", "识别字幕", lucide.Subtitles, !canAI, func() { v.startAI(aiSubtitle) })
		v.aiTool(c, "去停顿", "去停顿", lucide.AudioLines, !canAI, func() { v.startAI(aiSilence) })
		v.tool(c, tr("添加或删除播放头踩点"), lucide.Flag, e.Length == 0, toolGhost, e.toggleBeat)
		ui.Spacer(c)
		magnet, snap := toolGhost, toolGhost
		if p.Magnet {
			magnet = toolSelected
		}
		if !v.snapOff {
			snap = toolSelected
		}
		v.tool(c, tr("主轨磁吸"), lucide.Magnet, false, magnet, func() { e.SetMagnet(!p.Magnet) })
		v.tool(c, tr("吸附"), lucide.MoveHorizontal, false, snap, func() { v.snapOff = !v.snapOff })
		v.tool(c, tr("增轨"), lucide.Layers, p.Lanes >= edit.MaxLanes, toolGhost, e.AddLane)
		toolRule(c)
		v.tool(c, tr("缩小"), lucide.ZoomOut, false, toolGhost, func() { v.zoom(t.scale / 1.4) })
		value := ui.NewSignal(math.Log(t.scale))
		if ui.Slider(c, value, math.Log(.025), math.Log(12)).Step(.025).A11yLabel(tr("时间线缩放")).Layout(layout.W(104)).Changed() {
			v.zoom(math.Exp(value.Peek()))
		}
		v.tool(c, tr("放大"), lucide.ZoomIn, false, toolGhost, func() { v.zoom(t.scale * 1.4) })
		v.tool(c, tr("适应窗口"), lucide.Expand, false, toolGhost, func() {
			t.scale = max(.025, min(12, float64(max(1, t.rect.W-laneLabel-24))/float64(max(150, e.Length))))
			t.offset = 0
		})
	}, layout.H(39), layout.Middle(), layout.PadVH(0, 8), layout.Gap(2))
	rule(c)
	ui.Div(c, layout.H(height)).Paint(func(_ *paint.List, r geom.Rect) { t.viewport = r }).Body(func() {
		ui.Scroll(c, func() {
			v.region(c, "playhead", func() { v.trackCanvas(c, p, height) }, e.events.head, e.events.viewport, e.events.selection)
		}, layout.Fill())
	})
}

func (v *View) aiTool(c *ui.Context, name, label string, glyph *icon.Icon, disabled bool, action func()) {
	v.actionBox(c, name, disabled, toolGhost, func(ink color.NRGBA) {
		glyphColor := accent
		if disabled {
			glyphColor = muted
		}
		ui.Icon(c, glyph).Size(15).Color(glyphColor)
		ui.Text(c, tr(label)).Size(12).Strong().Color(ink)
	}, action, layout.Dir(layout.Row), layout.H(28), layout.PadVH(0, 8), layout.Middle(), layout.Gap(5))
}

func toolRule(c *ui.Context) {
	ui.Div(c, layout.Size(1, 18)).Bg(lineStrong)
}

func (v *View) zoom(scale float64) {
	defer v.Editor.events.zoom.Notify()
	t := &v.timelineUI
	anchor := float64(v.Editor.Head)
	x := (anchor - t.offset) * t.scale
	t.scale = max(.025, min(12, scale))
	t.offset = max(0, anchor-x/t.scale)
}

func (v *View) trackCanvas(c *ui.Context, p edit.Project, height float32) {
	e, t := v.Editor, &v.timelineUI
	rows := trackRows(p)
	content := rulerHeight + laneHeight*float32(rows)
	if p.Lanes < edit.MaxLanes {
		content += newLaneHeight
	}
	b := ui.Div(c, layout.H(max(height, content))).Bg(panel).Clip().
		Label(tr("时间线")).Semantics(a11y.RoleSlider, tr("播放头")).A11y(func(node *a11y.Node) {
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
		e.events.viewport.Notify()
	}
	if dx, dy, ok := c.WheelFor(b.ID()); ok {
		pt, _ := c.Pointer()
		if t.rect.Contains(pt) && float64(pt.X) >= t.origin() {
			if dy != 0 && rulerHeight > pt.Y-t.rect.Y {
				at := t.timeAt(pt.X)
				e.events.zoom.Notify()
				t.scale = max(.025, min(12, t.scale*math.Exp(-float64(dy)*.007)))
				t.offset = at - (float64(pt.X)-t.origin())/t.scale
			}
			t.offset = max(0, min(float64(edit.MaxFrames), t.offset+float64(dx)/t.scale))
			e.events.viewport.Notify()
		}
	}
	if t.rect.W > 0 {
		for _, ev := range c.PointerEvents() {
			v.Dispatch(func() {
				if v.trackPointer(p, ev) {
					if ev.Kind == input.Press {
						c.SetFocus(b.ID())
					}
					e.events.viewport.Notify()
				}
			})
		}
	}
	for _, ev := range c.KeysFor(b.ID()) {
		if ev.Down && ev.Mods == 0 {
			v.Dispatch(func() {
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
				e.events.viewport.Notify()
			})
		}
	}
	if t.drag.mode != 0 || e.SelectedID != 0 || v.captionEdit != nil {
		// ClaimEscape only routes keyboard Escape to the focused widget.
		c.ClaimEscape(b.ID())
	}
	style := c.TextStyle(11, text.Regular)
	style.FontFamily = "JetBrains Mono, Menlo"
	b.Body(func() {
		ui.Comp(c, drawTracks, v)
		// Keep the guide above the playhead and the track buttons above both.
		ui.Div(c, layout.Abs(0, 0, 0, 0)).Paint(func(l *paint.List, r geom.Rect) {
			base := r.X + laneLabel
			l.Glyphs(geom.Pt(r.X+10, r.Y+7), text.Shape(timecode(e.Head), style, text.Options{}).Glyphs, muted)
			head := float32(float64(r.X) + laneLabel + (float64(e.Head)-t.offset)*t.scale)
			if head >= base && head <= r.Right() {
				l.Line(geom.Pt(head, r.Y+12), geom.Pt(head, r.Bottom()), 1, accent)
				l.Fill(geom.R(max(base, head-5), r.Y+3, 10, 11), geom.Rad(2), accent)
			}
			if d := t.drag; d.moved && d.guide >= 0 {
				x := float32(float64(r.X) + laneLabel + (float64(d.guide)-t.offset)*t.scale)
				l.Line(geom.Pt(x, r.Y), geom.Pt(x, r.Bottom()), 1, snapColor)
			}
		})
		ui.Comp(c, drawTrackHeads, v)
	})
}

// Keep the ruler, clips, waveform and track controls independent of the clock.
func drawTracks(c *ui.Context, v *View) {
	e, t := v.Editor, &v.timelineUI
	s := e.events
	s.project.Get(c)
	s.viewport.Get(c)
	s.zoom.Get(c)
	s.selection.Get(c)
	s.visuals.Get(c)
	s.locale.Get(c)
	if v.onRegion != nil {
		v.onRegion("tracks")
	}
	style := c.TextStyle(11, text.Regular)
	style.FontFamily = "JetBrains Mono, Menlo"
	b := ui.Div(c, layout.Abs(0, 0, 0, 0))
	t.hover, t.hoverIn = c.Pointer()
	t.hoverIn = t.hoverIn && t.drag.mode == 0 && v.assetDrag.id == 0 && !field(&v.exportOpen).Get(c) && !e.Exporting()
	b.Paint(func(l *paint.List, r geom.Rect) { t.rect = r; v.paintTracks(l, r, e.Project(), style) })
}

func drawTrackHeads(c *ui.Context, v *View) {
	v.Editor.events.project.Get(c)
	v.Editor.events.locale.Get(c)
	p := v.Editor.Project()
	for row, key := range tracksInDisplayOrder(p) {
		ui.Key(c, key, func() { v.trackHead(c, p, key, row) })
	}
}

func (v *View) trackHead(c *ui.Context, p edit.Project, key, row int) {
	name, _, _ := laneInfo(p, key)
	switch name {
	case "主轨":
	case "字幕":
		name = "字幕轨"
	case "歌词":
		name = "歌词轨"
	case "画中画", "文本", "贴纸", "音频":
		name = fmt.Sprintf(tr("%s轨 %d"), tr(name), key)
	case "特效轨":
		name = fmt.Sprintf("%s %d", tr(name), key)
	}
	state := p.Track(key)
	hide, mute := p.TrackEffects(key)
	ui.Row(c, func() {
		toggle := func(offName, onName string, offIcon, onIcon *icon.Icon, on bool, change func(*edit.TrackState)) {
			label, glyph, style := offName, offIcon, toolGhost
			if on {
				label, glyph, style = onName, onIcon, toolSelected
			}
			ui.Tooltip(c, joinLabel(tr(label), tr(name)), func() {
				button := v.actionBox(c, joinLabel(tr(label), tr(name)), false, style, func(ink color.NRGBA) {
					ui.Icon(c, glyph).Size(13).Color(ink)
				}, func() {
					next := v.Editor.Project().Track(key)
					change(&next)
					v.Editor.SetTrack(key, next)
					if key == edit.CaptionTrack && next.Locked {
						v.captionEdit = nil
					}
				}, layout.Size(20, 22), layout.Center())
				button.A11yState(a11y.Toggleable)
				if on {
					button.A11yState(a11y.Pressed)
				}
			})
		}
		toggle("锁定", "解锁", lucide.LockOpen, lucide.Lock, state.Locked, func(s *edit.TrackState) { s.Locked = !s.Locked })
		if hide {
			toggle("隐藏", "显示", lucide.Eye, lucide.EyeOff, state.Hidden, func(s *edit.TrackState) { s.Hidden = !s.Hidden })
		}
		if mute {
			toggle("静音", "取消静音", lucide.Volume2, lucide.VolumeX, state.Muted, func(s *edit.TrackState) { s.Muted = !s.Muted })
		}
	}, layout.Abs(0, rulerHeight+laneHeight*float32(row)+15, layout.Unset, layout.Unset), layout.W(laneLabel), layout.End(), layout.Gap(2), layout.PadVH(0, 4))
}

func (v *View) trackPointer(p edit.Project, ev input.Pointer) bool {
	t, e := &v.timelineUI, v.Editor
	d := &t.drag
	if ev.Kind == input.Press && ev.Button == input.ButtonLeft && t.rect.Intersect(t.viewport).Contains(ev.Pos) && float64(ev.Pos.X) >= t.origin() {
		frame, row := t.frame(ev.Pos.X), t.trackAt(ev.Pos.Y)
		tracks := tracksInDisplayOrder(p)
		lane := edit.NewTrack
		if row >= 0 && row < len(tracks) {
			lane = tracks[row]
		}
		v.captionEdit = nil
		if lane == edit.LyricsTrack {
			e.Seek(frame)
			v.libraryTab, v.aiFocus = libraryAI, aiLyrics
			return true
		}
		if lane == edit.CaptionTrack && len(p.Captions) > 0 {
			for i, caption := range p.Captions {
				if frame >= caption.Start && frame < caption.End {
					if p.Track(edit.CaptionTrack).Locked {
						e.SetError(edit.ErrTrackLocked)
						return true
					}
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
		if ok && p.Track(c.Track).Locked {
			e.Select(0)
			e.SetError(edit.ErrTrackLocked)
			*d = gesture{}
			return true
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
				if d.err != nil {
					e.SetError(d.err)
				} else {
					e.MoveClip(d.item.ID, d.lane, d.at)
				}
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
	low := 0
	if d.mode == trimLeft && d.item.Track == 0 && p.Magnet && (d.item.Reversed || d.item.Curve != nil) {
		low = -edit.MaxFrames
	}
	d.at = max(low, min(edit.MaxFrames, start+delta))
	d.guide = -1
	if d.mode == move {
		tracks := tracksInDisplayOrder(p)
		d.lane = tracks[max(0, min(t.trackAt(pos.Y), p.Lanes-1))]
		d.err = p.MoveTarget(d.item, d.lane)
		if d.err != nil {
			return
		}
	}
	if !v.snapOff && d.at >= 0 {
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
				label = fmt.Sprintf(tr("%d:%02d帧"), f/edit.FPS, f%edit.FPS)
			}
			if x+60 < r.Right() {
				l.Glyphs(geom.Pt(x+4, r.Y+4), text.Shape(label, style, text.Options{}).Glyphs, muted)
			}
		}
		l.Line(geom.Pt(x, r.Y+rulerHeight-height), geom.Pt(x, r.Y+rulerHeight), 1, muted)
	}
	for _, beat := range p.Beats {
		x := t.x(beat)
		if x >= base && x < r.Right() {
			l.Fill(geom.R(x-1, r.Y+rulerHeight-12, 3, 12), geom.Rad(1), accent)
		}
	}
	order := tracksInDisplayOrder(p)
	rows := len(order)
	var trackRow [edit.MaxLanes]int
	headStyle := style
	headStyle.FontFamily = "Manrope, PingFang SC"
	for i, key := range order {
		y := r.Y + rulerHeight + laneHeight*float32(i)
		label, glyph, ink := laneInfo(p, key)
		if key >= 0 {
			trackRow[key] = i
		}
		bg := laneBackground
		if key == 0 {
			bg = mainBackground
		}
		l.Fill(geom.R(base, y, max(0, r.Right()-base), laneHeight), geom.Radii{}, bg)
		drawGlyph(l, glyph, r.X+10, y+19, 14, ink)
		l.Glyphs(geom.Pt(r.X+32, y+18), text.Shape(tr(label), headStyle, text.Options{}).Glyphs, ink)
		l.Line(geom.Pt(r.X, y), geom.Pt(r.Right(), y), 1, line)
	}
	if p.Lanes < edit.MaxLanes {
		y := r.Y + rulerHeight + laneHeight*float32(rows)
		l.Line(geom.Pt(r.X, y), geom.Pt(r.Right(), y), 1, line)
		l.StrokeDashed(geom.R(base+8, y+5, max(0, r.Right()-base-16), newLaneHeight-10), geom.Rad(5), 1, lineStrong, []float32{4, 4})
		drawGlyph(l, lucide.Plus, base+18, y+9, 14, muted)
		l.Glyphs(geom.Pt(base+38, y+8), text.Shape(tr("拖到这里新建轨道"), headStyle, text.Options{}).Glyphs, muted)
	}
	l.Line(geom.Pt(base, r.Y), geom.Pt(base, r.Bottom()), 1, line)
	l.Clip(geom.R(base, r.Y+rulerHeight, max(0, r.Right()-base), r.H-rulerHeight), geom.Radii{})
	if p.MainLength() == 0 {
		box := geom.R(base+8, r.Y+rulerHeight+float32(trackRow[0])*laneHeight+6, max(0, r.Right()-base-16), laneHeight-12)
		l.StrokeDashed(box, geom.Rad(6), 1, lineStrong, []float32{4, 4})
		drawGlyph(l, lucide.Plus, box.X+12, box.Y+12, 15, muted)
		l.Glyphs(geom.Pt(box.X+34, box.Y+11), text.Shape(tr("把视频拖到这里，开始剪辑"), headStyle, text.Options{}).Glyphs, muted)
	}
	for _, clip := range p.Items {
		if t.drag.moved && t.drag.err == nil && t.drag.item.ID == clip.ID {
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
		v.paintClip(l, r, p, clip, trackRow[clip.Track], headStyle)
	}
	for row, track := range order {
		var cues []edit.Caption
		fill := textClip
		switch track {
		case edit.CaptionTrack:
			cues = p.Captions
		case edit.LyricsTrack:
			cues, fill = p.Lyrics, audioClip
		}
		for _, caption := range cues {
			if caption.End < first || caption.Start > last {
				continue
			}
			x, y := t.x(caption.Start), r.Y+rulerHeight+float32(row)*laneHeight+3
			b := geom.R(x, y, max(2, t.x(caption.End)-x-1), laneHeight-6)
			l.Fill(b, geom.Rad(5), fill)
			l.Clip(b, geom.Rad(5))
			l.Glyphs(geom.Pt(x+7, y+8), text.Shape(caption.Text, headStyle, text.Options{}).Glyphs, foreground)
			l.Pop()
			if track == edit.CaptionTrack && v.captionEdit != nil && v.captionEdit.index >= 0 && v.captionEdit.original == caption {
				l.Stroke(b, geom.Rad(5), 2, foreground)
			}
		}
	}
	for row, key := range order {
		state := p.Track(key)
		y := r.Y + rulerHeight + laneHeight*float32(row)
		lane := geom.R(base, y, max(0, r.Right()-base), laneHeight)
		if state.Hidden {
			l.Fill(lane, geom.Radii{}, color.NRGBA{R: 18, G: 20, B: 24, A: 154})
		}
		if state.Locked {
			l.Clip(lane, geom.Radii{})
			for x := base - laneHeight; x < r.Right(); x += 11 {
				l.Line(geom.Pt(x, lane.Bottom()), geom.Pt(x+laneHeight, y), 1, color.NRGBA{R: 114, G: 122, B: 136, A: 37})
			}
			l.Pop()
		}
	}
	mark := t.drop
	if t.drag.moved && t.drag.err != nil {
		mark = dropMarker{active: true, lane: t.drag.lane, err: t.drag.err}
	}
	if mark.active {
		row, h := mark.lane, float32(laneHeight)
		if row == edit.NewTrack {
			row, h = rows, newLaneHeight
		} else if row == edit.CaptionTrack || row == edit.LyricsTrack {
			row = slices.Index(order, row)
		} else if row >= 0 && row < p.Lanes {
			row = trackRow[row]
		}
		y := r.Y + rulerHeight + laneHeight*float32(row)
		lane := geom.R(base, y, max(0, r.Right()-base), h)
		if mark.err == nil {
			l.Fill(lane, geom.Radii{}, color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 52})
			x := max(base+1, min(r.Right()-1, t.x(mark.at)))
			l.Line(geom.Pt(x, y+2), geom.Pt(x, y+h-2), 2, accent)
		} else {
			l.Fill(lane, geom.Radii{}, color.NRGBA{R: 185, G: 66, B: 61, A: 70})
			l.Glyphs(geom.Pt(base+10, y+8), text.Shape(mark.err.Error(), headStyle, text.Options{}).Glyphs, foreground)
		}
	}
	l.Pop()

}

func laneInfo(p edit.Project, index int) (string, *icon.Icon, color.NRGBA) {
	if index == 0 {
		return "主轨", lucide.Film, accent
	}
	if index == edit.CaptionTrack {
		return "字幕", lucide.Subtitles, secondary
	}
	if index == edit.LyricsTrack {
		return "歌词", lucide.Music, secondary
	}
	var kind edit.ItemKind
	found := false
	for _, item := range p.Items {
		if item.Track == index {
			if found && item.Kind != kind {
				return fmt.Sprintf(tr("副轨 %d"), index), lucide.Layers, secondary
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
		case edit.EffectItem:
			return "特效轨", lucide.WandSparkles, secondary
		default:
			return "画中画", lucide.Film, secondary
		}
	}
	return fmt.Sprintf(tr("副轨 %d"), index), lucide.Layers, muted
}

func (v *View) paintClip(l *paint.List, r geom.Rect, p edit.Project, c edit.Item, row int, style text.Style) {
	t := &v.timelineUI
	x, y := t.x(c.Start), r.Y+rulerHeight+float32(row)*laneHeight+3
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
	case edit.EffectItem:
		bg = uiColor(0x6b499d)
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
			src := c.SourceAt(c.Duration * (2*i + 1) / (2 * n))
			if thumb := data.thumbnail(src, a.Frames); thumb != nil {
				l.DrawImage(thumb, geom.R(x+float32(i)*w/float32(n), y, w/float32(n), box.H-14), geom.Radii{})
			}
		}
		if t.hoverIn && box.Intersect(t.viewport).Contains(t.hover) && float64(t.hover.X) >= t.origin() {
			offset := max(0, min(c.Duration-1, int(math.Floor(t.timeAt(t.hover.X)))-c.Start))
			if thumb := data.thumbnail(c.SourceAt(offset), a.Frames); thumb != nil {
				width := min(w, (box.H-16)*16/9)
				left := max(x, min(box.Right()-width, t.hover.X-width/2))
				l.DrawImage(thumb, geom.R(left, y+16, width, box.H-16), geom.Rad(3))
				l.Fill(geom.R(t.hover.X, y, 1, box.H), geom.Radii{}, accent)
			}
		}
		if len(data.Wave) > 0 && !c.Frozen {
			l.Fill(geom.R(x, box.Bottom()-14, w, 14), geom.Radii{}, shade)
			left, right := max(x, float32(t.origin())), min(x+w, r.Right())
			for px := left; px < right; px += 3 {
				at := c.SourceAt(int(float64((px-x)/w) * float64(c.Duration)))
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
			label = tr("定格 · ") + label
		}
		if c.Speed() != 100 {
			label = fmt.Sprintf("%g× · %s", float64(c.Speed())/100, label)
		}
		if c.Curve != nil {
			label = tr("曲线 · ") + label
		}
		if c.Reversed {
			label = tr("倒放 · ") + label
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
	if s := c.Appearance(); !c.Frozen && (c.Kind == "" || c.Kind == edit.MusicItem) &&
		(s.FadeIn > 0 || s.FadeOut > 0 || len(c.KeyframesFor(edit.KeyGain)) > 0) {
		left, right := max(x, float32(t.origin())), min(box.Right(), r.Right())
		point := func(px float32) geom.Point {
			at := float64((px-x)/w) * float64(c.Duration)
			return geom.Pt(px, box.Bottom()-2-float32(c.AudioGain(at, false))*9)
		}
		for px := left; px < right; px += 3 {
			l.Line(point(px), point(min(px+3, right)), 1.25, accent)
		}
	}
	for _, at := range c.KeyframeTimes() {
		px := x + float32(at*t.scale)
		py := box.Bottom() - 7
		l.Line(geom.Pt(px-3, py), geom.Pt(px, py-3), 2, foreground)
		l.Line(geom.Pt(px, py-3), geom.Pt(px+3, py), 2, foreground)
		l.Line(geom.Pt(px+3, py), geom.Pt(px, py+3), 2, foreground)
		l.Line(geom.Pt(px, py+3), geom.Pt(px-3, py), 2, foreground)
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

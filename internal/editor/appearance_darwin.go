//go:build darwin && cgo

package editor

import (
	"fmt"
	"math"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"yijian/internal/edit"
)

type appearanceDialog struct {
	id                int
	kind              edit.ItemKind
	style             edit.Style
	label             string
	transition        bool
	maxFrames, frames int
}

func (v *View) openAppearance(c edit.Item) {
	v.Editor.Pause()
	v.inspectorUI = appearanceDialog{id: c.ID, kind: c.Kind, style: c.Appearance(), label: c.Text}
}

func number(c *ui.Context, label string, value *int, low, high int) {
	ui.Row(c, func() {
		ui.Text(c, label)
		ui.Spacer(c)
		f := float64(*value)
		if ui.InputNumber(c, &f).Min(float64(low)).Max(float64(high)).Step(1).Precision(0).Width(96).A11yLabel(label).Changed() {
			*value = min(high, max(low, int(f)))
		}
	}, layout.Middle())
}

func (v *View) dialogs(c *ui.Context) {
	d, e := &v.inspectorUI, v.Editor
	if open := d.id != 0; open {
		title := "片段属性"
		if d.transition {
			title = "叠化"
		}
		m := ui.Modal(c, &open, title).Width(550).Centered().OkText("应用").CancelText("取消").Body(func() {
			ui.Column(c, func() {
				if d.transition {
					number(c, "叠化帧数", &d.frames, 0, d.maxFrames)
					return
				}
				if d.kind == edit.TextItem {
					ui.Input(c, &d.label).A11yLabel("文字内容").Changed()
				}
				if d.kind == edit.StickerItem {
					label := map[string]string{"star": "星形", "heart": "心形"}[d.label]
					if ui.Select(c, &label, ui.Opts("星形", "心形")).A11yLabel("贴纸形状").Changed() {
						d.label = map[string]string{"星形": "star", "心形": "heart"}[label]
					}
				}
				s := &d.style
				ui.Row(c, func() {
					if d.kind != edit.MusicItem {
						ui.Column(c, func() {
							number(c, "水平位置", &s.X, -200, 200)
							number(c, "垂直位置", &s.Y, -200, 200)
							number(c, "缩放 %", &s.Scale, 10, 400)
							number(c, "透明度 %", &s.Opacity, 0, 100)
						}, layout.Grow(1), layout.Gap(5))
					}
					ui.Column(c, func() {
						if d.kind == "" {
							number(c, "亮度", &s.Light, -100, 100)
							number(c, "饱和度 %", &s.Saturation, 0, 200)
							label := map[string]string{"": "原色", "mono": "黑白", "warm": "暖色"}[s.Filter]
							if ui.Select(c, &label, ui.Opts("原色", "黑白", "暖色")).A11yLabel("滤镜").Changed() {
								s.Filter = map[string]string{"原色": "", "黑白": "mono", "暖色": "warm"}[label]
							}
						}
						if d.kind == "" || d.kind == edit.MusicItem {
							number(c, "音量 %", &s.Gain, 0, 200)
							number(c, "淡入帧数", &s.FadeIn, 0, 300)
							number(c, "淡出帧数", &s.FadeOut, 0, 300)
							ui.Checkbox(c, "静音", &s.Mute).Changed()
						}
					}, layout.Grow(1), layout.Gap(5))
				}, layout.Gap(24))
			}, layout.Gap(8))
		})
		if m.Ok() {
			if d.transition {
				e.Dissolve(d.id, d.frames)
			} else {
				e.Style(d.id, d.style, d.label)
			}
			d.id = 0
		}
		if !open {
			d.id = 0
		}
	}
	if v.exportOpen {
		m := ui.Modal(c, &v.exportOpen, "导出 MP4").Width(420).Centered().OkText("选择保存位置").CancelText("取消").Body(func() {
			label := fmt.Sprintf("%dp", v.exportShort)
			if ui.Select(c, &label, ui.Opts("720p", "1080p")).A11yLabel("导出分辨率").Changed() {
				v.exportShort = 1080
				if label == "720p" {
					v.exportShort = 720
				}
			}
			w, h := e.Project().Ratio.Dimensions(v.exportShort)
			ui.Text(c, fmt.Sprintf("%d × %d · 30 fps · H.264 / AAC", w, h))
		})
		if m.Ok() {
			v.exportOpen = false
			v.Choose(ExportVideo)
		}
	}
}

type canvasGesture struct {
	id             int
	start          geom.Point
	style, updated edit.Style
	label          string
	resize         bool
	distance       float64
}

func (v *View) canvas(c *ui.Context) {
	e := v.Editor
	box := ui.Div(c, layout.Grow(1)).Label("画布").Bg(stageColor).Clip()
	box.Interact(input.CursorPointer)
	for _, p := range c.PointerEvents() {
		if v.canvasPointer(p) {
			c.Invalidate()
		}
	}
	box.Paint(func(list *paint.List, r geom.Rect) {
		if e.Picture == nil {
			v.Stage, v.canvasBox = geom.Rect{}, geom.Rect{}
			return
		}
		ratio := float32(e.Picture.Rect.Dx()) / float32(e.Picture.Rect.Dy())
		w, h := min(r.W, r.H*ratio), min(r.H, r.W/ratio)
		v.Stage = geom.R(r.X+(r.W-w)/2, r.Y+(r.H-h)/2, w, h)
		if s := e.PictureSurface; s != nil {
			list.External(s.Texture(v.Stage, e.PictureSeq))
		} else {
			list.DrawImage(e.Picture, v.Stage, geom.Radii{})
		}
		v.LastDrawnSeq = e.PictureSeq
		v.canvasBox = geom.Rect{}
		item, ok := e.Project().Item(e.SelectedID)
		if !ok || item.Kind == edit.MusicItem || e.Head < item.Start || e.Head >= item.End() {
			return
		}
		s := item.Appearance()
		if v.canvasDrag.id == item.ID {
			s = v.canvasDrag.updated
		}
		rw, rh := w, h
		switch item.Kind {
		case edit.TextItem:
			rw, rh = w*.4, h*.13
		case edit.StickerItem:
			rw, rh = min(w, h)*.2, min(w, h)*.2
		}
		rw, rh = rw*float32(s.Scale)/100, rh*float32(s.Scale)/100
		x, y := v.Stage.X+w*(.5+float32(s.X)/100), v.Stage.Y+h*(.5+float32(s.Y)/100)
		v.canvasBox = geom.R(x-rw/2, y-rh/2, rw, rh)
		b := v.canvasBox
		clipped := geom.R(b.X+1, b.Y+1, max(0, b.W-2), max(0, b.H-2))
		if !clipped.Empty() {
			list.Stroke(clipped, geom.Radii{}, 1, accent)
			for _, pt := range []geom.Point{geom.Pt(b.X+3, b.Y+3), geom.Pt(b.Right()-3, b.Bottom()-3)} {
				list.Fill(geom.R(pt.X-3, pt.Y-3, 6, 6), geom.Radii{}, accent)
			}
		}
	})
}

func (v *View) canvasPointer(p input.Pointer) bool {
	e, d := v.Editor, &v.canvasDrag
	if p.Kind == input.Press && p.Button == input.ButtonLeft && v.canvasBox.Contains(p.Pos) {
		item, ok := e.Project().Item(e.SelectedID)
		if !ok {
			return false
		}
		s := item.Appearance()
		b := v.canvasBox
		top := p.Pos.X-b.X < 12 && p.Pos.Y-b.Y < 12
		bottom := b.Right()-p.Pos.X < 12 && b.Bottom()-p.Pos.Y < 12
		*d = canvasGesture{id: item.ID, start: p.Pos, style: s, updated: s, label: item.Text,
			resize: top || bottom, distance: max(1, math.Hypot(float64(p.Pos.X-b.Center().X), float64(p.Pos.Y-b.Center().Y)))}
		e.Pause()
		return true
	}
	if d.id == 0 {
		return false
	}
	if p.Kind == input.Cancel {
		*d = canvasGesture{}
		e.needPicture()
		return true
	}
	if p.Kind != input.Move && p.Kind != input.Release {
		return false
	}
	d.updated = d.style
	if d.resize {
		xx := v.Stage.X + v.Stage.W*(.5+float32(d.style.X)/100)
		yy := v.Stage.Y + v.Stage.H*(.5+float32(d.style.Y)/100)
		f := math.Hypot(float64(p.Pos.X-xx), float64(p.Pos.Y-yy)) / d.distance
		d.updated.Scale = max(10, min(400, int(math.Round(float64(d.style.Scale)*f))))
	} else {
		d.updated.X = max(-200, min(200, d.style.X+int(math.Round(100*float64(p.Pos.X-d.start.X)/float64(v.Stage.W)))))
		d.updated.Y = max(-200, min(200, d.style.Y+int(math.Round(100*float64(p.Pos.Y-d.start.Y)/float64(v.Stage.H)))))
	}
	if p.Kind == input.Release {
		id, s, label := d.id, d.updated, d.label
		*d = canvasGesture{}
		e.Style(id, s, label)
	} else {
		e.previewStyle(d.id, d.updated)
	}
	return true
}

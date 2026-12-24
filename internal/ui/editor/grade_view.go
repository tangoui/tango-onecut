//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"math"
	"path/filepath"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
)

type gradeInspector struct {
	item            edit.Item
	pending         edit.Grade
	tab, band, mode string
	point           int
	lutItem         int
	graph           geom.Rect
	dragging        bool
	dragPoint       edit.CurvePoint
}

var gradeBands = []edit.Preset{{ID: "red", Name: "红"}, {ID: "orange", Name: "橙"}, {ID: "yellow", Name: "黄"}, {ID: "green", Name: "绿"},
	{ID: "cyan", Name: "青"}, {ID: "blue", Name: "蓝"}, {ID: "purple", Name: "紫"}, {ID: "magenta", Name: "品红"}}
var gradeChannels = []edit.Preset{{ID: "rgb", Name: "RGB"}, {ID: "r", Name: "红"}, {ID: "g", Name: "绿"}, {ID: "b", Name: "蓝"}}

func (v *View) advancedGrade(c *ui.Context, project edit.Project, item edit.Item) {
	e, d := v.Editor, &v.gradeUI
	if d.item.ID != item.ID {
		*d = gradeInspector{tab: "HSL", band: "red", mode: "rgb", point: 2}
	}
	if d.item != item {
		d.item, d.pending = item, item.Grade
	}
	locked := project.Track(item.Track).Locked
	at := float64(e.Head - item.Start)
	v.inspectorTabs(c, []string{"HSL", "曲线", "LUT"}, d.tab, func(tab string) {
		d.tab, d.dragging = tab, false
	})
	inspectorScroll(c, func() {
		ui.Column(c, func() {
			switch d.tab {
			case "HSL":
				v.selectPreset(c, tr("色相段"), &d.band, gradeBands)
				band := edit.PresetIndex(gradeBands, d.band)
				for component, label := range []string{"色相", "饱和度", "亮度"} {
					limit := 100
					if component == 0 {
						limit = 180
					}
					name := joinLabel(tr(gradeBands[band].Name), tr(label))
					v.keyAdjustment(c, item, edit.GradeHSLKey(band, component), name, &d.pending.HSL[band][component], -limit, limit)
				}
			case "曲线":
				v.gradeCurve(c, item, at, locked)
			case "LUT":
				v.button(c, tr("导入 3D LUT"), lucide.Import, locked, func() { d.lutItem = item.ID; v.Choose(ImportGradeLUT) })
				if item.Grade.LUT != "" {
					name := filepath.Base(item.Grade.LUT)
					ui.Text(c, name).Size(12).Ellipsis().Layout(layout.MinW(0))
					v.keyAdjustment(c, item, edit.KeyLUTStrength, "LUT 强度 %", &d.pending.Strength, 0, 100)
					v.button(c, tr("移除 LUT"), lucide.Trash2, locked, func() {
						d.pending.LUT, d.pending.Strength = "", 0
						if e.history.SetGrade(item.ID, d.pending) {
							e.edited()
						}
					})
				}
			}
		}, layout.Gap(8))
	}, 10)
	preview := item
	preview.Grade = d.pending
	if d.dragging {
		channel := edit.PresetIndex(gradeChannels, d.mode)
		preview = preview.WithGradePointAt(at, channel, d.point, d.dragPoint)
	}
	if preview != item && !locked {
		e.setPropertyPreview(item, preview)
	} else {
		e.clearPropertyPreview()
	}
	if d.pending != item.Grade && !locked {
		ui.Row(c, func() {
			v.button(c, tr("取消调色修改"), lucide.X, false, func() { d.pending = item.Grade })
			v.primary(c, tr("应用调色"), lucide.Check, false, func() {
				if e.history.SetGrade(item.ID, d.pending) {
					e.edited()
				}
			})
		}, layout.PadVH(5, 10), layout.Gap(4))
	}
}

func (v *View) gradeCurve(c *ui.Context, item edit.Item, at float64, locked bool) {
	e, d := v.Editor, &v.gradeUI
	v.selectPreset(c, tr("曲线通道"), &d.mode, gradeChannels)
	channel := edit.PresetIndex(gradeChannels, d.mode)
	base := item
	base.Grade = d.pending
	current := base.Evaluated(at).Grade
	pos := func(p edit.CurvePoint) geom.Point {
		return geom.Pt(d.graph.X+d.graph.W*float32(p.X)/1000, d.graph.Bottom()-d.graph.H*float32(p.Y)/1000)
	}
	if !locked && d.graph.W > 0 {
		for _, p := range c.PointerEvents() {
			if p.Kind == input.Press && p.Button == input.ButtonLeft {
				for i := range 5 {
					dot := pos(current.Point(channel, i))
					if math.Hypot(float64(dot.X-p.Pos.X), float64(dot.Y-p.Pos.Y)) <= 9 {
						d.point, d.dragging, d.dragPoint = i, true, current.Point(channel, i)
						e.Pause()
						v.Editor.events.inspector.Notify()
						break
					}
				}
			}
			if d.dragging && p.Kind == input.Cancel {
				d.dragging = false
				v.Editor.events.inspector.Notify()
			}
			if !d.dragging || p.Kind != input.Move && p.Kind != input.Release {
				continue
			}
			low, high := edit.GradePointXRange(d.point)
			x := int(math.Round(float64((p.Pos.X - d.graph.X) * 1000 / d.graph.W)))
			y := int(math.Round(float64((d.graph.Bottom() - p.Pos.Y) * 1000 / d.graph.H)))
			d.dragPoint = edit.CurvePoint{X: max(low, min(high, x)), Y: max(0, min(1000, y))}
			if p.Kind == input.Release {
				d.dragging = false
				if e.history.SetGradePoint(item.ID, float64(e.Head-item.Start), channel, d.point, d.dragPoint) {
					e.edited()
				}
			}
			v.Editor.events.inspector.Notify()
		}
	}
	ui.Div(c, layout.H(115), layout.Fill()).Bg(panelAlt).Radius(5).Label(tr("调色曲线图")).Paint(func(l *paint.List, r geom.Rect) {
		d.graph = geom.R(r.X+11, r.Y+11, max(1, r.W-22), max(1, r.H-22))
		l.Line(pos(edit.CurvePoint{}), pos(edit.CurvePoint{X: 1000, Y: 1000}), 1, lineStrong)
		var previous geom.Point
		for i := range 5 {
			p := current.Point(channel, i)
			if d.dragging && i == d.point {
				p = d.dragPoint
			}
			dot := pos(p)
			if i > 0 {
				l.Line(previous, dot, 1.5, accent)
			}
			ink := foreground
			if i == d.point {
				ink = accent
			}
			l.Fill(geom.R(dot.X-4, dot.Y-4, 8, 8), geom.Rad(4), ink)
			previous = dot
		}
	})
	var points = []edit.Preset{{ID: "0", Name: "1"}, {ID: "1", Name: "2"}, {ID: "2", Name: "3"}, {ID: "3", Name: "4"}, {ID: "4", Name: "5"}}
	key := points[d.point].ID
	v.selectPreset(c, tr("曲线控制点"), &key, points, func() { d.point = edit.PresetIndex(points, key) })
	d.point = edit.PresetIndex(points, key)
	pt := d.pending.Point(channel, d.point)
	commit := func() { d.pending.Curves[channel][d.point] = pt }
	if low, high := edit.GradePointXRange(d.point); low != high {
		v.keyAdjustment(c, item, edit.GradeCurveKey(channel, d.point, false), fmt.Sprintf(tr("点 %d 输入"), d.point+1), &pt.X, low, high, commit)
	}
	v.keyAdjustment(c, item, edit.GradeCurveKey(channel, d.point, true), fmt.Sprintf(tr("点 %d 输出"), d.point+1), &pt.Y, 0, 1000, commit)
}

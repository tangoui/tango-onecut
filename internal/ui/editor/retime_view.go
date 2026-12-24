//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"math"
	"slices"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
)

var curvePresets = []edit.Preset{
	{ID: "montage", Name: "蒙太奇"}, {ID: "hero", Name: "英雄时刻"}, {ID: "bullet", Name: "子弹时间"},
	{ID: "jump", Name: "跳接"}, {ID: "flash-in", Name: "闪进"}, {ID: "flash-out", Name: "闪出"},
	{ID: "custom", Name: "自定义"},
}

var presetRates = map[string][]int{
	"montage": {160, 360, 65, 240, 100}, "hero": {240, 100, 40, 100, 240},
	"bullet": {350, 70, 25, 70, 350}, "jump": {100, 500, 100, 500, 100},
	"flash-in": {500, 230, 100, 60, 100}, "flash-out": {100, 60, 100, 230, 500},
}

type curveInspector struct {
	item   edit.Item
	tab    string
	preset string
	points []edit.SpeedPoint
}

func (v *View) retimeSettings(c *ui.Context, item edit.Item, d *appearanceDialog) {
	e := v.Editor
	curve := &v.curveUI
	if curve.item != item {
		tab := curve.tab
		points := item.SpeedPoints()
		if tab == "" || curve.item.ID != item.ID {
			tab = "常规"
			if len(points) > 0 {
				tab = "曲线"
			}
		}
		if len(points) == 0 {
			points = []edit.SpeedPoint{{At: 0, Rate: item.Speed()}, {At: 1, Rate: item.Speed()}}
		}
		*curve = curveInspector{item: item, tab: tab, preset: "custom", points: points}
	}
	locked := e.Project().Track(item.Track).Locked
	v.inspectorTabs(c, []string{"常规", "曲线"}, curve.tab, func(tab string) { curve.tab = tab })
	if curve.tab == "常规" {
		v.speedSettings(c, item, d)
		if item.Curve != nil {
			v.button(c, tr("使用常规变速"), lucide.Check, locked, func() {
				if e.history.SetSpeed(item.ID, d.speed) {
					e.edited()
				}
			})
		}
	} else {
		v.curveSettings(c, item, locked)
	}
	section(c, tr("播放方向"), func() {
		if job := e.reversing; job != nil {
			keyValue(c, tr("生成倒放代理"), fmt.Sprintf("%d%%", job.progress.Load()))
			v.button(c, tr("取消倒放代理"), lucide.X, false, e.cancelReverse)
			return
		}
		label := "倒放"
		if item.Reversed {
			label = "恢复正放"
		}
		v.button(c, label, lucide.RotateCcw, locked, func() { e.reverse(item) })
	})
}

func (v *View) curveSettings(c *ui.Context, item edit.Item, locked bool) {
	d := &v.curveUI
	before := d.preset
	v.selectPreset(c, tr("曲线预设"), &d.preset, curvePresets, func() {
		if rates := presetRates[d.preset]; before != d.preset && len(rates) > 0 {
			d.points = make([]edit.SpeedPoint, len(rates))
			for i, rate := range rates {
				d.points[i] = edit.SpeedPoint{At: float64(i) / float64(len(rates)-1), Rate: rate}
			}
		}
	})
	ui.Div(c, layout.H(84), layout.Fill()).Bg(panelAlt).Radius(5).Label(tr("速度曲线")).Paint(func(l *paint.List, r geom.Rect) {
		r = geom.R(r.X+10, r.Y+9, r.W-20, r.H-18)
		point := func(p edit.SpeedPoint) geom.Point {
			return geom.Pt(r.X+r.W*float32(p.At), r.Bottom()-r.H*float32(math.Log(float64(p.Rate)/10)/math.Log(100)))
		}
		y := point(edit.SpeedPoint{Rate: 100}).Y
		l.Line(geom.Pt(r.X, y), geom.Pt(r.Right(), y), 1, lineStrong)
		for i, p := range d.points {
			at := point(p)
			if i > 0 {
				l.Line(point(d.points[i-1]), at, 1.5, accent)
			}
			l.Fill(geom.R(at.X-3, at.Y-3, 6, 6), geom.Rad(3), foreground)
		}
	})
	for i := range d.points {
		p := &d.points[i]
		label := fmt.Sprintf(tr("控制点 %d"), i+1)
		section(c, label, func() {
			if i > 0 && i < len(d.points)-1 {
				at := p.At * 100
				v.decimalField(c, label+"位置 %", &at, d.points[i-1].At*100+.1, d.points[i+1].At*100-.1, .1, 1, func() {
					if at != p.At*100 {
						p.At, d.preset = at/100, "custom"
					}
				})
			}
			rate := float64(p.Rate) / 100
			v.decimalField(c, label+"倍率", &rate, .1, 10, .05, 2, func() {
				if n := int(math.Round(rate * 100)); n != p.Rate {
					p.Rate, d.preset = n, "custom"
				}
			})
			if i > 0 && i < len(d.points)-1 {
				v.button(c, "删除"+label, lucide.Minus, locked, func() {
					d.points, d.preset = slices.Delete(d.points, i, i+1), "custom"
				})
			}
		})
		if len(d.points) <= i {
			break
		}
	}
	area := 0.0
	widest := 0
	for i := 1; i < len(d.points); i++ {
		a, b := d.points[i-1], d.points[i]
		area += (b.At - a.At) * float64(a.Rate+b.Rate) / 2
		if d.points[widest+1].At-d.points[widest].At < b.At-a.At {
			widest = i - 1
		}
	}
	v.button(c, tr("添加速度控制点"), lucide.Plus, locked || len(d.points) >= 32, func() {
		a, b := d.points[widest], d.points[widest+1]
		d.points = slices.Insert(d.points, widest+1, edit.SpeedPoint{At: (a.At + b.At) / 2, Rate: (a.Rate + b.Rate) / 2})
		d.preset = "custom"
	})
	keyValue(c, tr("片段时长"), timecode(int(math.Ceil(float64(item.SourceSpan())/area))))
	v.primary(c, tr("应用速度曲线"), lucide.Check, locked, func() {
		if v.Editor.history.SetSpeedCurve(item.ID, d.points) {
			v.Editor.edited()
		} else {
			v.Editor.SetError(edit.ErrDropOverlap)
		}
	})
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image/color"
	"math"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/edit"
)

var keyframeEasings = []edit.Preset{
	{ID: "", Name: "线性"}, {ID: "in", Name: "缓入"},
	{ID: "out", Name: "缓出"}, {ID: "in-out", Name: "缓入缓出"},
}

func (v *View) keyAdjustment(c *ui.Context, item edit.Item, property edit.Property, label string, value *int, low, high int, after ...func()) {
	next := float64(*value)
	v.keyProperty(c, item, property, label, &next, func(current *float64, commit func()) {
		n := int(math.Round(*current))
		v.adjustment(c, label, &n, low, high, func() {
			*current = float64(n)
			commit()
			*value = int(next)
			for _, fn := range after {
				fn()
			}
		})
	})
}

func (v *View) keyProperty(c *ui.Context, item edit.Item, property edit.Property, label string, base *float64, input func(*float64, func())) {
	e := v.Editor
	at := float64(e.Head - item.Start)
	p := e.Project()
	inside := at >= 0 && at < float64(item.Duration)
	locked := p.Track(item.Track).Locked
	keys := item.KeyframesFor(property)
	var selected edit.Keyframe
	current, previous, next := false, -1, -1
	for _, key := range keys {
		if key.At < 0 || key.At >= float64(item.Duration) {
			continue
		}
		frame := int(math.Round(key.At))
		switch {
		case frame == int(at):
			if !current || math.Abs(key.At-at) < math.Abs(selected.At-at) {
				current, selected = true, key
			}
		case frame < int(at):
			previous = frame
		case next < 0 && frame < item.Duration:
			next = frame
		}
	}
	value := *base
	if len(keys) > 0 {
		value = item.ValueAt(property, at)
		if current {
			value = selected.Value
		}
	}
	original := value
	update := func(at, value float64, easing edit.Easing) {
		if e.history.SetKeyframe(item.ID, property, at, value, easing) {
			e.edited()
		}
	}
	commit := func() {
		if value != original && !locked {
			if len(keys) == 0 {
				*base = value
			} else if inside {
				if current {
					update(selected.At, value, selected.Ease)
				} else {
					update(float64(e.Head-item.Start), value, edit.Linear)
				}
			}
		}
	}
	ui.Row(c, func() {
		ui.Column(c, func() { input(&value, commit) }, layout.Grow(1), layout.MinW(0))
		style, name := toolGhost, joinLabel(tr("添加"), joinLabel(tr(label), tr("关键帧")))
		if current {
			style, name = toolSelected, joinLabel(tr("删除"), joinLabel(tr(label), tr("关键帧")))
		}
		v.actionBox(c, name, !inside || locked, style, func(ink color.NRGBA) {
			ui.Text(c, "◆").Size(12).Color(ink)
		}, func() {
			if current {
				if e.history.DeleteKeyframe(item.ID, property, selected.At) {
					e.edited()
				}
			} else {
				update(float64(e.Head-item.Start), value, edit.Linear)
			}
		}, layout.Size(22, 24), layout.Center())
	}, layout.Middle(), layout.Gap(3))
	if len(keys) == 0 {
		return
	}
	ui.Row(c, func() {
		for i, dest := range []int{previous, next} {
			name, glyph := joinLabel(tr([2]string{"上一个", "下一个"}[i]), joinLabel(tr(label), tr("关键帧"))), [2]string{"‹", "›"}[i]
			v.actionBox(c, name, dest < 0, toolGhost, func(ink color.NRGBA) {
				ui.Text(c, glyph).Size(15).Color(ink)
			}, func() { e.Seek(item.Start + dest) }, layout.Size(22, 20), layout.Center())
		}
		if current && !locked {
			ease := string(selected.Ease)
			v.selectPreset(c, joinLabel(tr(label), tr("插值")), &ease, keyframeEasings, func() {
				if ease != string(selected.Ease) {
					update(selected.At, selected.Value, edit.Easing(ease))
				}
			})
		}
	}, layout.Middle(), layout.Gap(4))
}

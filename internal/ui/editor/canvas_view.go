//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon/lucide"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

var backgroundModes = []edit.Preset{
	{ID: "", Name: "默认"}, {ID: edit.BackgroundColor, Name: "纯色"},
	{ID: edit.BackgroundBlur, Name: "模糊"}, {ID: edit.BackgroundImage, Name: "图片"},
}

func (v *View) backgroundSettings(c *ui.Context, item edit.Item) {
	e := v.Editor
	locked := e.Project().Track(item.Track).Locked
	section(c, tr("画布背景"), func() {
		bg := item.Background
		commit := func() {
			if bg != item.Background && e.history.SetBackground(item.ID, bg, false) {
				e.edited()
			}
		}
		mode := bg.Mode
		if !locked {
			v.selectPreset(c, tr("背景模式"), &mode, backgroundModes, func() {
				if mode != bg.Mode {
					switch mode {
					case edit.BackgroundImage:
						v.backgroundTarget = item.ID
						v.Choose(ImportBackgroundImage)
					case edit.BackgroundBlur:
						bg = edit.CanvasBackground{Mode: mode, Blur: 50}
					default:
						bg = edit.CanvasBackground{Mode: mode}
					}
				}
				commit()
			})
		}
		if !locked {
			switch bg.Mode {
			case edit.BackgroundColor:
				color := bg.Color | 0xff000000
				v.colorField(c, "背景颜色", &color, func() { bg.Color = color & 0xffffff; commit() })
			case edit.BackgroundBlur:
				v.adjustment(c, tr("背景模糊 %"), &bg.Blur, 0, 100, commit)
			case edit.BackgroundImage:
				v.button(c, tr("更换背景图片"), lucide.Image, v.picking, func() {
					v.backgroundTarget = item.ID
					v.Choose(ImportBackgroundImage)
				})
			}

		}
		v.button(c, tr("背景应用到全部片段"), lucide.Copy, locked, func() {
			if e.history.SetBackground(item.ID, bg, true) {
				e.edited()
			}
		})
	})
}

func (v *View) importBackground(path string) error {
	e := v.Editor
	p := e.Project()
	item, ok := p.Item(v.backgroundTarget)
	if !ok || item.Kind != "" || p.Track(item.Track).Locked {
		return apptext.Error("请选择可编辑的视频片段")
	}
	path, err := importCanvasImage(path, e.path)
	if err != nil {
		return err
	}
	if e.history.SetBackground(item.ID, edit.CanvasBackground{Mode: edit.BackgroundImage, Image: path}, false) {
		e.edited()
	}
	return nil
}

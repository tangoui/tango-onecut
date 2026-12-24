//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func presetName(presets []edit.Preset, id string) string {
	if i := edit.PresetIndex(presets, id); i >= 0 {
		return presets[i].Name
	}
	return ""
}

func (v *View) selectPreset(c *ui.Context, label string, id *string, presets []edit.Preset, after ...func()) {
	options := make([]ui.Option, len(presets))
	for i, p := range presets {
		options[i] = ui.Option{Label: p.Name, Value: p.ID}
	}
	ui.Row(c, func() {
		ui.Text(c, tr(label)).Size(12).Color(secondary)
		ui.Spacer(c)
		draft := ui.NewSignal(*id)
		if selectControl(c, draft, options).Size(ui.Small).Width(112).A11yLabel(tr(label)).Changed() {
			*id = draft.Peek()
			for _, commit := range after {
				commit()
			}
			v.formChanged()
		}
	}, layout.Middle())
}

func (v *View) presetLibrary(c *ui.Context, tab libraryTab, presets []edit.Preset, disabled bool, choose func(string)) {
	suffix := "转场"
	if tab == libraryFilter {
		suffix = "滤镜"
	} else if tab == libraryEffect {
		suffix = "特效"
	}
	for row := range slices.Chunk(presets, 2) {
		ui.Row(c, func() {
			for _, preset := range row {
				a11y := joinLabel(tr(preset.Name), tr(suffix))
				if tab == libraryTransition && preset.ID == "" {
					a11y = "设置叠化"
				}
				img := presetThumbnails()[tab][preset.ID]
				v.actionBox(c, a11y, disabled, toolSolid, func(ink color.NRGBA) {
					ui.Div(c, layout.H(38), layout.Fill()).Clip().Radius(4).Paint(func(l *paint.List, r geom.Rect) {
						if img != nil {
							l.DrawImage(img, r, geom.Radii{})
						}
					})
					ui.Text(c, tr(preset.Name)).Size(11).Color(ink).Align(ui.AlignCenter).Layout(layout.Stretch()).Ellipsis()
				}, func() { choose(preset.ID) }, layout.H(64), layout.Grow(1), layout.Basis(0), layout.Gap(3))
			}
			for range 2 - len(row) {
				ui.Div(c, layout.Grow(1), layout.Basis(0))
			}
		}, layout.Gap(5))
	}
}

func (v *View) decimalField(c *ui.Context, name string, value *float64, low, high, step float64, precision int, after ...func()) {
	ui.Row(c, func() {
		ui.Text(c, tr(name)).Size(12).Color(secondary)
		ui.Spacer(c)
		draft := ui.NewSignal(*value)
		if ui.InputNumber(c, draft).Min(low).Max(high).Step(step).Precision(precision).Size(ui.Small).Width(76).A11yLabel(tr(name)).Changed() {
			*value = draft.Peek()
			for _, commit := range after {
				commit()
			}
			v.formChanged()
		}
	}, layout.Middle())
}

func (v *View) speedSettings(c *ui.Context, item edit.Item, d *appearanceDialog) {
	section(c, tr("常规变速"), func() {
		rate := float64(d.speed) / 100
		v.decimalField(c, tr("变速倍数"), &rate, .1, 10, .01, 2, func() { d.speed = min(1000, max(10, int(math.Round(rate*100)))) })
		d.speed = min(1000, max(10, int(math.Round(rate*100))))
		ui.Row(c, func() {
			for _, speed := range []int{50, 100, 150, 200, 300} {
				style := toolSolid
				if d.speed == speed {
					style = toolSelected
				}
				name := fmt.Sprintf("%g×", float64(speed)/100)
				v.actionBox(c, name, false, style, func(ink color.NRGBA) {
					ui.Text(c, tr(name)).Size(11).Color(ink)
				}, func() { d.speed = speed }, layout.Size(34, 25), layout.Center())
			}
		}, layout.Gap(4))
		keyValue(c, tr("片段时长"), timecode((item.SourceSpan()+d.speed-1)/d.speed))
		keyValue(c, tr("音调"), tr("保持"))
	})
}

func (v *View) gradeSettings(c *ui.Context, item edit.Item, d *appearanceDialog) {
	section(c, tr("滤镜"), func() {
		before := d.look.Filter
		v.selectPreset(c, tr("滤镜"), &d.look.Filter, edit.Filters, func() {
			if before != d.look.Filter {
				d.style.Filter, d.look.Strength = "", 100
			}
		})
		if before != d.look.Filter {
			d.style.Filter, d.look.Strength = "", 100
		}
		if d.look.Filter != "" {
			v.keyAdjustment(c, item, edit.KeyStrength, "滤镜强度 %", &d.look.Strength, 0, 100)
		}
	})
	section(c, tr("调节"), func() {
		v.keyAdjustment(c, item, edit.KeyLight, "亮度", &d.style.Light, -100, 100)
		v.keyAdjustment(c, item, edit.KeyContrast, "对比度", &d.look.Contrast, -100, 100)
		v.keyAdjustment(c, item, edit.KeySaturation, "饱和度 %", &d.style.Saturation, 0, 200)
		v.keyAdjustment(c, item, edit.KeyTemperature, "色温", &d.look.Temperature, -100, 100)
		v.keyAdjustment(c, item, edit.KeyTint, "色调", &d.look.Tint, -100, 100)
		v.keyAdjustment(c, item, edit.KeyHighlights, "高光", &d.look.Highlights, -100, 100)
		v.keyAdjustment(c, item, edit.KeyShadows, "阴影", &d.look.Shadows, -100, 100)
		v.keyAdjustment(c, item, edit.KeySharpen, "锐化", &d.look.Sharpen, 0, 100)
		v.keyAdjustment(c, item, edit.KeyVignette, "暗角", &d.look.Vignette, 0, 100)
	})
}

func (v *View) animationSettings(c *ui.Context, d *appearanceDialog) {
	for _, group := range []struct {
		name, fade, slide, spin string
		a                       *edit.Animation
	}{
		{"入场动画", "渐显", "滑入", "旋入", &d.look.In},
		{"出场动画", "渐隐", "滑出", "旋出", &d.look.Out},
		{"循环动画", "呼吸", "摆动", "旋转", &d.look.Loop},
	} {
		section(c, group.name, func() {
			presets := []edit.Preset{{ID: "", Name: "无"}, {ID: "fade", Name: group.fade},
				{ID: "zoom", Name: "缩放"}, {ID: "slide", Name: group.slide}, {ID: "spin", Name: group.spin}}
			if d.original.Kind == edit.TextItem || d.original.Kind == edit.StickerItem {
				presets = append(presets, edit.Animations[5:]...)
			}
			if d.original.Kind == edit.TextItem {
				presets = append(presets, edit.TextAnimations[len(edit.Animations):]...)
			}
			v.selectPreset(c, group.name, &group.a.Kind, presets)
			if group.a.Kind == "" {
				group.a.Frames = 0
			} else {
				if group.a.Frames == 0 {
					group.a.Frames = 15
				}
				v.adjustment(c, group.name+"帧数", &group.a.Frames, 2, 300)
			}
		})
	}
}

var presetThumbnails = sync.OnceValue(func() map[libraryTab]map[string]*image.RGBA {
	const w, h = 96, 54
	makeCard := func(alternate bool) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				c := color.RGBA{R: 29 + byte(x), G: 81 + byte(y), B: 126 + byte(x/2), A: 255}
				if alternate {
					c = color.RGBA{R: 118 + byte(x), G: 55 + byte(y), B: 25 + byte(y), A: 255}
				}
				if (x-36)*(x-36)+(y-18)*(y-18) < 81 {
					c = color.RGBA{R: 242, G: 197, B: 122, A: 255}
				}
				if y > h*2/3+(x%27)/4 {
					c.R, c.G, c.B = c.R/2, c.G/2, c.B/2
				}
				img.SetRGBA(x, y, c)
			}
		}
		return img
	}
	a, b := makeCard(false), makeCard(true)
	base := engine.LayerParams{.5, .5, 1, 1, 1, 1}
	cpu, _ := engine.OpenCPUComposition(w, h)
	defer cpu.Close()
	sets := map[libraryTab][]edit.Preset{libraryFilter: edit.Filters, libraryTransition: edit.TransitionKinds, libraryEffect: edit.Effects}
	result := make(map[libraryTab]map[string]*image.RGBA)
	for tab, presets := range sets {
		result[tab] = make(map[string]*image.RGBA)
		for _, preset := range presets {
			layers := []engine.VideoLayer{{Image: a, Params: base}}
			switch tab {
			case libraryFilter:
				applyLook(&layers[0].Params, edit.Look{Filter: preset.ID, Strength: 100}, "", 0)
			case libraryEffect:
				layers = append(layers, effectLayer(preset.ID, 92, 1))
			case libraryTransition:
				const progress = .32
				layers = append(layers, engine.VideoLayer{Image: b, Params: base})
				for i := range layers {
					applyTransition(&layers[i].Params, preset.ID, progress, i == 1)
				}
				if preset.ID == "white" || preset.ID == "black" {
					layers = append(layers, flashTransition(preset.ID, progress))
				}
			}
			img := image.NewRGBA(a.Rect)
			if cpu.Compose(layers, img.Pix) == nil {
				result[tab][preset.ID] = img
			}
		}
	}
	return result
})

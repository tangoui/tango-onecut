//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/text"

	"onecut/internal/core/edit"
)

var overlayThumbnails = sync.OnceValue(func() map[string]*image.RGBA {
	out := make(map[string]*image.RGBA)
	for _, presets := range [][]edit.TextPreset{edit.WordArt, edit.TextTemplates} {
		for _, p := range presets {
			out[p.ID] = renderText(p.Text, p.Style, 400, 400, 180, 1, 1)
		}
	}
	for _, p := range edit.Stickers {
		out[p.ID] = sticker(p.ID, 64, rgb(0xf4b740))
	}
	return out
})

var installedFonts = sync.OnceValue(func() []string {
	_ = registerTextFonts()
	names := text.Families()
	names = slices.DeleteFunc(names, func(s string) bool { return slices.Contains(bundledFonts, s) })
	slices.Sort(names)
	return slices.Compact(names)
})

func (v *View) textLibrary(c *ui.Context) {
	e := v.Editor
	libraryHeading(c, tr("新建文本"), func() {
		v.tool(c, tr("字幕工具"), lucide.Subtitles, false, toolGhost, func() { v.libraryTab, v.aiFocus = libraryAI, aiSubtitle })
	})
	if v.textLibraryTab == "" {
		v.textLibraryTab = "花字"
	}
	v.inspectorTabs(c, []string{"花字", "模板", "字体"}, v.textLibraryTab, func(tab string) { v.textLibraryTab = tab })
	switch v.textLibraryTab {
	case "花字", "模板":
		presets := edit.WordArt
		if v.textLibraryTab == "模板" {
			presets = edit.TextTemplates
		}
		if v.textLibraryTab == "花字" {
			v.primary(c, tr("文字"), lucide.Plus, false, func() { e.AddOverlay(edit.TextItem, tr("新文字")) })
		}
		v.textPresetTiles(c, presets, v.textLibraryTab, func(p edit.TextPreset) {
			selected, ok := e.Project().Item(e.SelectedID)
			if v.textLibraryTab == "花字" && ok && selected.Kind == edit.TextItem {
				e.setTypography(selected, selected.Appearance(), selected.Text, selected.Look, selected.Speed(), p.Style)
				return
			}
			e.addStyledOverlay(edit.TextItem, tr(p.Text), p.Style)
		})
	case "字体":
		ui.Input(c, field(&v.fontQuery)).Placeholder(tr("搜索字体")).A11yLabel(tr("搜索字体")).Changed()
		query := strings.ToLower(strings.TrimSpace(field(&v.fontQuery).Get(c)))
		for _, group := range []struct {
			name  string
			fonts []string
		}{{"随包字体", bundledFonts}, {"系统字体", installedFonts()}} {
			ui.Text(c, tr(group.name)).Strong().Size(11).Color(muted)
			var names []string
			for _, font := range group.fonts {
				if strings.Contains(strings.ToLower(font), query) {
					names = append(names, font)
				}
			}
			for row := range slices.Chunk(names, 2) {
				ui.Row(c, func() {
					for _, name := range row {
						ui.Key(c, name, func() {
							v.actionBox(c, tr("应用字体 ")+name, false, toolSolid, func(ink color.NRGBA) {
								ui.Text(c, "Aa").FontFamily(name).Size(20).Color(ink)
								ui.Text(c, name).Size(10).Color(ink).Ellipsis().Layout(layout.Fill())
							}, func() {
								if item, ok := e.Project().Item(e.SelectedID); ok && item.Kind == edit.TextItem {
									style := item.Typography()
									style.Font = name
									e.setTypography(item, item.Appearance(), item.Text, item.Look, item.Speed(), style)
								} else {
									style := edit.DefaultTextStyle(0)
									style.Font = name
									e.addStyledOverlay(edit.TextItem, "新文字", style)
								}
							}, layout.H(57), layout.Grow(1), layout.Basis(0), layout.MinW(0), layout.Center())
						})
					}
					if len(row) == 1 {
						ui.Div(c, layout.Grow(1), layout.Basis(0))
					}
				}, layout.Gap(5))
			}
		}
	}
}

func (v *View) overlayTile(c *ui.Context, a11y, label string, img image.Image, action func()) {
	v.actionBox(c, a11y, false, toolSolid, func(ink color.NRGBA) {
		ui.Div(c, layout.H(36), layout.Fill()).Clip().Paint(func(l *paint.List, r geom.Rect) {
			if img != nil && !img.Bounds().Empty() {
				r = geom.R(r.X+4, r.Y, max(0, r.W-8), r.H)
				l.DrawImage(img, fitRect(r, float32(img.Bounds().Dx())/float32(img.Bounds().Dy())), geom.Radii{})
			}
		})
		ui.Text(c, tr(label)).Size(11).Color(ink).Align(ui.AlignCenter).Layout(layout.Stretch()).Ellipsis()
	}, action, layout.H(60), layout.Grow(1), layout.Basis(0), layout.MinW(0), layout.Gap(2))
}

func (v *View) textPresetTiles(c *ui.Context, presets []edit.TextPreset, kind string, choose func(edit.TextPreset)) {
	for row := range slices.Chunk(presets, 2) {
		ui.Row(c, func() {
			for _, preset := range row {
				ui.Key(c, preset.ID, func() {
					label := joinLabel(tr("应用"), tr(kind)) + " " + tr(preset.Name)
					v.overlayTile(c, label, preset.Name, overlayThumbnails()[preset.ID], func() { choose(preset) })
				})
			}
			if len(row) == 1 {
				ui.Div(c, layout.Grow(1), layout.Basis(0))
			}
		}, layout.Gap(5))
	}
}

func (v *View) stickerLibrary(c *ui.Context) {
	libraryHeading(c, tr("贴纸"), func() { v.primary(c, tr("导入贴纸"), lucide.Import, false, func() { v.Choose(ImportSticker) }) })
	for _, asset := range v.Editor.Project().Assets {
		if !asset.Sticker {
			continue
		}
		ui.Key(c, asset.ID, func() {
			ui.Row(c, func() {
				ui.Text(c, filepath.Base(asset.Path)).Size(11).Ellipsis().Layout(layout.Grow(1))
				if asset.Check() != nil {
					v.tool(c, "重定位贴纸 "+filepath.Base(asset.Path), lucide.FolderOpen, false, toolGhost, func() {
						v.relinkAsset = asset.ID
						v.Choose(RelinkSticker)
					})
				} else {
					v.tool(c, "再添加贴纸 "+filepath.Base(asset.Path), lucide.Plus, false, toolGhost, func() {
						v.Editor.SetError(v.Editor.AddSticker(asset.Path))
					})
				}
			}, layout.Middle(), layout.Gap(5))
		})
	}
	for row := range slices.Chunk(edit.Stickers, 3) {
		ui.Row(c, func() {
			for _, p := range row {
				ui.Key(c, p.ID, func() {
					v.overlayTile(c, joinLabel(tr("添加"), tr(p.Name)), p.Name, overlayThumbnails()[p.ID], func() { v.Editor.AddOverlay(edit.StickerItem, p.ID) })
				})
			}
		}, layout.Gap(5))
	}
}

func (v *View) colorField(c *ui.Context, label string, value *uint32, after ...func()) {
	ui.Row(c, func() {
		ui.Text(c, tr(label)).Size(12).Color(secondary)
		ui.Spacer(c)
		tint := ui.NewSignal(argb(*value))
		presets := []color.NRGBA{argb(0xffffffff), argb(0xff101117), argb(0xffff576c), argb(0xffffd86b),
			argb(0xff6ee1a7), argb(0xff69d5ff), argb(0xffa988ff), argb(0)}
		if ui.ColorPicker(c, tint).Size(ui.Small).Placement(ui.Top).A11yLabel(tr(label)).Presets(presets...).AllowClear().Changed() {
			tint := tint.Peek()
			*value = uint32(tint.A)<<24 | uint32(tint.R)<<16 | uint32(tint.G)<<8 | uint32(tint.B)
			for _, commit := range after {
				commit()
			}
			v.formChanged()
		}
	}, layout.Middle())
}

func (v *View) typographyFields(c *ui.Context, style *edit.TextStyle) {
	section(c, tr("字体"), func() {
		families := append(slices.Clone(bundledFonts), installedFonts()...)
		options := []ui.Option{{Label: "系统默认", Value: ""}}
		for _, name := range families {
			options = append(options, ui.Option{Label: name, Value: name})
		}
		if style.Font != "" && !slices.Contains(families, style.Font) {
			options = append(options, ui.Option{Label: style.Font, Value: style.Font})
		}
		draft := ui.NewSignal(style.Font)
		if selectControl(c, draft, options).Layout(layout.Fill()).A11yLabel(tr("字体选择")).Changed() {
			style.Font = draft.Peek()
			v.formChanged()
		}
		v.number(c, tr("字号"), &style.Size, 12, 240)
		ui.Row(c, func() {
			if checked := ui.NewSignal(style.Bold); ui.Checkbox(c, tr("粗体"), checked).Changed() {
				style.Bold = checked.Peek()
				v.formChanged()
			}
			if checked := ui.NewSignal(style.Italic); ui.Checkbox(c, tr("斜体"), checked).Changed() {
				style.Italic = checked.Peek()
				v.formChanged()
			}
			if checked := ui.NewSignal(style.Underline); ui.Checkbox(c, tr("下划线"), checked).Changed() {
				style.Underline = checked.Peek()
				v.formChanged()
			}
		}, layout.Gap(6))
		v.number(c, tr("字间距"), &style.Tracking, -8, 72)
		v.number(c, tr("行间距"), &style.LineSpacing, -30, 160)
		v.selectPreset(c, tr("对齐"), &style.Align, []edit.Preset{{ID: "", Name: "默认"}, {ID: "left", Name: "左对齐"},
			{ID: "center", Name: "居中"}, {ID: "right", Name: "右对齐"}})
	})
	section(c, tr("填充"), func() {
		v.colorField(c, "文字颜色", &style.Fill)
		v.colorField(c, "渐变末端颜色", &style.Gradient)
	})
	section(c, tr("描边"), func() {
		v.colorField(c, "描边颜色", &style.Stroke)
		v.number(c, tr("描边宽度"), &style.StrokeWidth, 0, 24)
	})
	section(c, tr("阴影"), func() {
		v.colorField(c, "阴影颜色", &style.Shadow)
		v.number(c, tr("阴影水平偏移"), &style.ShadowX, -48, 48)
		v.number(c, tr("阴影垂直偏移"), &style.ShadowY, -48, 48)
		v.number(c, tr("阴影模糊"), &style.ShadowBlur, 0, 48)
	})
	section(c, tr("背景框"), func() {
		v.colorField(c, "背景颜色", &style.Background)
		v.number(c, tr("背景圆角"), &style.Corner, 0, 100)
		v.number(c, tr("背景内边距"), &style.Padding, 0, 100)
	})
}

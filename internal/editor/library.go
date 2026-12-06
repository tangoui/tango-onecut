//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image/color"
	"path/filepath"
	"slices"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"yijian/internal/edit"
)

type libraryTab int

const (
	libraryMedia libraryTab = iota
	libraryAudio
	libraryText
	librarySticker
	libraryTransition
	libraryFilter
	libraryEffect
	libraryAI
)

func (v *View) setLibrary(tab libraryTab) {
	if v.libraryTab == libraryAI && tab != libraryAI {
		v.Editor.stopAudition()
	}
	v.libraryTab = tab
	v.aiFocus = ""
}

func (v *View) library(c *ui.Context, p edit.Project, width float32) {
	categories := []struct {
		label, accessible string
		glyph             *icon.Icon
	}{
		{"媒体", "媒体", lucide.Film},
		{"音频", "音频分类", lucide.Music},
		{"文本", "文本", lucide.Type},
		{"贴纸", "贴纸分类", lucide.Sticker},
		{"转场", "转场", lucide.Blend},
		{"滤镜", "滤镜分类", lucide.SlidersHorizontal},
		{"特效", "特效分类", lucide.WandSparkles},
		{"AI 工具", "本地 AI", lucide.Sparkles},
	}
	ui.Row(c, func() {
		ui.Scroll(c, func() {
			ui.Column(c, func() {
				for i, cat := range categories {
					tab := libraryTab(i)
					style := toolGhost
					if v.libraryTab == tab {
						style = toolSelected
					}
					actionBox(c, cat.accessible, false, style, func(ink color.NRGBA) {
						ui.Icon(c, cat.glyph).Size(19).Color(ink)
						ui.Text(c, cat.label).Size(10.5).Strong().Color(ink)
					}, func() { v.setLibrary(tab) }, layout.H(49), layout.Center(), layout.Gap(2))
				}
			}, layout.PadVH(8, 6), layout.Gap(2))
		}, layout.W(60))
		ui.Div(c, layout.W(1)).Bg(line)
		ui.Scroll(c, func() {
			ui.Column(c, func() {
				switch v.libraryTab {
				case libraryMedia:
					v.mediaLibrary(c, p, width-61)
				case libraryAudio:
					v.audioLibrary(c, p)
				case libraryText:
					v.textLibrary(c)
				case librarySticker:
					v.stickerLibrary(c)
				case libraryTransition:
					v.transitionLibrary(c, p)
				case libraryFilter:
					v.filterLibrary(c, p)
				case libraryEffect:
					v.effectLibrary(c, p)
				case libraryAI:
					v.localAI(c, p)
				}
			}, layout.Pad(12), layout.Gap(12))
		}, layout.Grow(1), layout.MinW(0))
	}, layout.W(width), layout.MinH(0)).Clip().Paint(func(_ *paint.List, r geom.Rect) { v.libraryRect = r })
}

func libraryHeading(c *ui.Context, title string, actions func()) {
	ui.Row(c, func() {
		ui.Text(c, title).Strong()
		if actions != nil {
			ui.Spacer(c)
			actions()
		}
	}, layout.Middle(), layout.H(30), layout.Gap(6))
}

func (v *View) mediaLibrary(c *ui.Context, p edit.Project, width float32) {
	libraryHeading(c, "素材", func() {
		primary(c, "导入视频", lucide.Import, false, func() { v.Choose(ImportVideo) })
	})
	ui.Row(c, func() { ui.Text(c, "本地素材").Size(12).Strong() }, layout.H(27), layout.PadVH(0, 10), layout.Middle()).
		Bg(panelAlt).Radius(7)
	var assets []edit.Asset
	for _, a := range p.Assets {
		if !a.Audio {
			assets = append(assets, a)
		}
	}
	if len(assets) == 0 {
		ui.Column(c, func() {
			ui.Icon(c, lucide.Film).Size(18).Color(muted)
			ui.Text(c, "暂无本地素材").Size(12).Color(muted)
		}, layout.H(77), layout.Center(), layout.Gap(7)).DashedBorder(1, lineStrong).Radius(10)
		return
	}
	columns := max(1, int((width-24+10)/114))
	tileWidth := (width - 24 - 10*float32(columns-1)) / float32(columns)
	for row := 0; row < len(assets); row += columns {
		ui.Row(c, func() {
			for _, a := range assets[row:min(len(assets), row+columns)] {
				v.assetTile(c, p, a, tileWidth)
			}
		}, layout.Gap(10))
	}
}

func (v *View) assetTile(c *ui.Context, p edit.Project, a edit.Asset, width float32) {
	e := v.Editor
	used := slices.ContainsFunc(p.Items, func(it edit.Item) bool { return it.Asset == a.ID })
	missing := a.Check() != nil
	ui.Column(c, func() {
		ui.Column(c, func() {
			if used {
				ui.Row(c, func() { ui.Text(c, "已添加").Size(10) }, layout.Abs(5, 5, layout.Unset, layout.Unset), layout.PadVH(1, 5)).
					Bg(shade).Radius(4)
			}
			ui.Row(c, func() {
				ui.Text(c, fmt.Sprintf("%02d:%02d", a.Frames/(edit.FPS*60), a.Frames/edit.FPS%60)).Size(10)
			}, layout.Abs(layout.Unset, layout.Unset, 5, 4), layout.PadVH(1, 5)).Bg(shade).Radius(4)
			ui.Column(c, func() {
				if missing {
					tool(c, "重定位", lucide.FolderOpen, false, toolSolid, func() { v.relinkAsset = a.ID; v.Choose(RelinkVideo) })
				} else {
					tool(c, "添加到主轨", lucide.Plus, false, toolSelected, func() { e.AddClip(a.ID) })
				}
			}, layout.Abs(layout.Unset, 3, 3, layout.Unset))
		}, layout.H(width*9/16)).Radius(7).Bg(panelAlt).Clip().Paint(func(l *paint.List, r geom.Rect) {
			if !missing {
				v.assetTargets[a.ID] = geom.R(r.X, r.Y, max(1, r.W-30), r.H)
			}
			if visual := e.Visuals[a.ID]; visual != nil && len(visual.Thumbs) > 0 {
				l.DrawImage(visual.Thumbs[0], r, geom.Rad(7))
			} else {
				drawGlyph(l, lucide.Film, r.Center().X-9, r.Center().Y-9, 18, muted)
			}
		})
		ui.Text(c, filepath.Base(a.Path)).Size(11.5).Color(secondary).Ellipsis()
	}, layout.W(width), layout.Gap(4))
}

func (v *View) audioLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, "本地音频", func() {
		primary(c, "导入配乐", lucide.Import, false, func() { v.Choose(ImportMusic) })
	})
	for _, a := range p.Assets {
		if !a.Audio {
			continue
		}
		ui.Row(c, func() {
			ui.Icon(c, lucide.Music).Size(16).Color(accent)
			ui.Column(c, func() {
				ui.Text(c, filepath.Base(a.Path)).Strong().Ellipsis()
				ui.Text(c, timecode(a.Frames)).Size(11).Color(muted)
			}, layout.Grow(1), layout.MinW(0))
			if a.Check() != nil {
				tool(c, "重定位", lucide.FolderOpen, false, toolSolid, func() { v.relinkAsset = a.ID; v.Choose(RelinkVideo) })
			}
		}, layout.Middle(), layout.Pad(8), layout.Gap(8)).Bg(panelAlt).Radius(8).Paint(func(_ *paint.List, r geom.Rect) {
			if a.Check() == nil {
				v.assetTargets[a.ID] = r
			}
		})
	}
}

func (v *View) textLibrary(c *ui.Context) {
	libraryHeading(c, "新建文本", nil)
	ui.Row(c, func() {
		libraryTile(c, "文字", "默认文本", lucide.Type, false, func() { v.Editor.AddOverlay(edit.TextItem, "新文字") })
		libraryTile(c, "字幕工具", "识别字幕", lucide.Subtitles, false, func() { v.libraryTab, v.aiFocus = libraryAI, aiSubtitle })
	}, layout.Gap(8))
}

func (v *View) stickerLibrary(c *ui.Context) {
	libraryHeading(c, "贴纸", nil)
	ui.Row(c, func() {
		libraryTile(c, "贴纸", "星形", lucide.Star, false, func() { v.Editor.AddOverlay(edit.StickerItem, "star") })
		libraryTile(c, "添加心形", "心形", lucide.Heart, false, func() { v.Editor.AddOverlay(edit.StickerItem, "heart") })
	}, layout.Gap(8))
}

func (v *View) transitionLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, "转场", nil)
	id := v.Editor.SelectedID
	item, _ := p.Item(id)
	presetLibrary(c, libraryTransition, edit.TransitionKinds, p.TransitionLimit(id) < 2 || p.Track(item.Track).Locked, func(kind string) {
		v.openTransition(p, id, kind)
	})
}

func (v *View) filterLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, "滤镜", nil)
	item, ok := p.Item(v.Editor.SelectedID)
	disabled := !ok || item.Kind != "" || p.Track(item.Track).Locked
	presetLibrary(c, libraryFilter, edit.Filters, disabled, func(kind string) {
		style, look := item.Appearance(), item.Look
		style.Filter = ""
		look.Filter, look.Strength = kind, 100
		if kind == "" {
			look.Strength = 0
		}
		v.Editor.SetAppearance(item, style, item.Text, look, item.Speed())
	})
}

func (v *View) effectLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, "特效", nil)
	presetLibrary(c, libraryEffect, edit.Effects, p.Length() == 0, v.Editor.AddEffect)
}

func libraryTile(c *ui.Context, name, label string, glyph *icon.Icon, disabled bool, action func()) {
	actionBox(c, name, disabled, toolSolid, func(ink color.NRGBA) {
		ui.Icon(c, glyph).Size(21).Color(ink)
		ui.Text(c, label).Size(11).Strong().Color(ink)
	}, action, layout.H(64), layout.Grow(1), layout.Basis(0), layout.Center(), layout.Gap(5))
}

func drawGlyph(l *paint.List, glyph *icon.Icon, x, y, size float32, col color.NRGBA) {
	icon.DrawWith(l, glyph, geom.R(x, y, size, size), col, icon.DrawOpts{})
}

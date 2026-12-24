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

	"onecut/internal/core/apptext"
	"onecut/internal/core/edit"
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
	defer v.Editor.events.library.Notify()
	if v.libraryTab == libraryAI && tab != libraryAI {
		v.Editor.stopAudition()
	}
	v.libraryTab = tab
	v.aiFocus = ""
}

func (v *View) library(c *ui.Context, p edit.Project, width float32) {
	// Cached paint may keep a tile without invoking its painter again.
	// Drop hit boxes only when the corresponding tile leaves this tab.
	for id := range v.assetTargets {
		a, ok := p.Asset(id)
		if !ok || !(v.libraryTab == libraryMedia && !a.Audio && !a.Sticker || v.libraryTab == libraryAudio && a.Audio) {
			delete(v.assetTargets, id)
		}
	}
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
	railWidth, rowHeight, glyphSize := float32(60), float32(49), float32(19)
	direction, verticalPadding := layout.Column, float32(8)
	if c.Size().H < 880 {
		railWidth, rowHeight, glyphSize = 76, 36, 15
		direction, verticalPadding = layout.Row, 4
		if c.Size().H < 680 {
			rowHeight = 26
		}
	}
	if apptext.IsEnglish() {
		railWidth = 98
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
					v.actionBox(c, cat.accessible, false, style, func(ink color.NRGBA) {
						ui.Icon(c, cat.glyph).Size(glyphSize).Color(ink)
						ui.Text(c, tr(cat.label)).Ellipsis().Size(10.5).Strong().Color(ink)
					}, func() { v.setLibrary(tab) }, layout.Dir(direction), layout.H(rowHeight), layout.Center(), layout.Gap(4))
				}
			}, layout.PadVH(verticalPadding, 6), layout.Gap(2))
		}, layout.W(railWidth))
		ui.Div(c, layout.W(1)).Bg(line)
		ui.Scroll(c, func() {
			ui.Column(c, func() {
				switch v.libraryTab {
				case libraryMedia:
					v.mediaLibrary(c, p, width-railWidth-1)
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
		ui.Text(c, tr(title)).Strong()
		if actions != nil {
			ui.Spacer(c)
			actions()
		}
	}, layout.Middle(), layout.H(30), layout.Gap(6))
}

func (v *View) mediaLibrary(c *ui.Context, p edit.Project, width float32) {
	libraryHeading(c, tr("素材"), func() {
		if apptext.IsEnglish() && width < 198 {
			v.tool(c, tr("导入视频"), lucide.Import, false, toolSolid, func() { v.Choose(ImportVideo) })
			return
		}
		v.primary(c, tr("导入视频"), lucide.Import, false, func() { v.Choose(ImportVideo) })
	})
	ui.Row(c, func() { ui.Text(c, tr("本地素材")).Size(12).Strong() }, layout.H(27), layout.PadVH(0, 10), layout.Middle()).
		Bg(panelAlt).Radius(7)
	var assets []edit.Asset
	for _, a := range p.Assets {
		if !a.Audio && !a.Sticker {
			assets = append(assets, a)
		}
	}
	if len(assets) == 0 {
		ui.Column(c, func() {
			ui.Icon(c, lucide.Film).Size(18).Color(muted)
			ui.Text(c, tr("暂无本地素材")).Size(12).Color(muted)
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
	if missing {
		delete(v.assetTargets, a.ID)
	}
	pointer, pointerIn := c.Pointer()
	ui.Column(c, func() {
		ui.Column(c, func() {
			if used {
				ui.Row(c, func() { ui.Text(c, tr("已添加")).Size(10) }, layout.Abs(5, 5, layout.Unset, layout.Unset), layout.PadVH(1, 5)).
					Bg(shade).Radius(4)
			}
			ui.Row(c, func() {
				ui.Text(c, fmt.Sprintf("%02d:%02d", a.Frames/(edit.FPS*60), a.Frames/edit.FPS%60)).Size(10)
			}, layout.Abs(layout.Unset, layout.Unset, 5, 4), layout.PadVH(1, 5)).Bg(shade).Radius(4)
			ui.Column(c, func() {
				if missing {
					v.tool(c, tr("重定位"), lucide.FolderOpen, false, toolSolid, func() { v.relinkAsset = a.ID; v.Choose(RelinkVideo) })
				} else {
					v.tool(c, tr("添加到主轨"), lucide.Plus, false, toolSelected, func() { e.AddClip(a.ID) })
				}
			}, layout.Abs(layout.Unset, 3, 3, layout.Unset))
		}, layout.H(width*9/16)).Radius(7).Bg(panelAlt).Clip().Paint(func(l *paint.List, r geom.Rect) {
			if !missing {
				v.assetTargets[a.ID] = geom.R(r.X, r.Y, max(1, r.W-30), r.H)
			}
			fraction := float32(0)
			scrubbing := pointerIn && r.Contains(pointer) && v.libraryRect.Contains(pointer) && v.assetDrag.id == 0 && !field(&v.exportOpen).Peek()
			if scrubbing {
				fraction = (pointer.X - r.X) / r.W
			}
			if thumb := e.Visuals[a.ID].thumbnail(int(fraction*float32(a.Frames)), a.Frames); thumb != nil {
				l.DrawImage(thumb, r, geom.Rad(7))
				if scrubbing {
					l.Fill(geom.R(pointer.X, r.Y, 1, r.H), geom.Radii{}, accent)
				}
			} else {
				drawGlyph(l, lucide.Film, r.Center().X-9, r.Center().Y-9, 18, muted)
			}
		})
		ui.Text(c, filepath.Base(a.Path)).Size(11.5).Color(secondary).Ellipsis()
	}, layout.W(width), layout.Gap(4))
}

func (v *View) audioLibrary(c *ui.Context, p edit.Project) {
	e := v.Editor
	libraryHeading(c, tr("本地音频"), func() {
		v.primary(c, tr("导入配乐"), lucide.Import, false, func() { v.Choose(ImportMusic) })
	})
	if rec := e.voiceover; rec != nil {
		ui.Row(c, func() {
			v.button(c, tr("结束录音"), lucide.Square, rec.stopping, func() { e.stopVoiceover(false) })
			v.tool(c, tr("取消录音"), lucide.X, false, toolGhost, func() { e.stopVoiceover(true) })
		}, layout.Middle(), layout.Gap(4))
	} else {
		v.button(c, tr("录制旁白"), lucide.Mic, e.history == nil, func() { e.startVoiceover(startMicrophone) })
	}
	for _, a := range p.Assets {
		if !a.Audio {
			continue
		}
		missing := a.Check() != nil
		if missing {
			delete(v.assetTargets, a.ID)
		}
		ui.Row(c, func() {
			ui.Icon(c, lucide.Music).Size(16).Color(accent)
			ui.Column(c, func() {
				ui.Text(c, filepath.Base(a.Path)).Strong().Ellipsis()
				ui.Text(c, timecode(a.Frames)).Size(11).Color(muted)
			}, layout.Grow(1), layout.MinW(0))
			if missing {
				v.tool(c, tr("重定位"), lucide.FolderOpen, false, toolSolid, func() { v.relinkAsset = a.ID; v.Choose(RelinkVideo) })
			}
		}, layout.Middle(), layout.Pad(8), layout.Gap(8)).Bg(panelAlt).Radius(8).Paint(func(_ *paint.List, r geom.Rect) {
			if !missing {
				v.assetTargets[a.ID] = r
			}
		})
	}
}

func (v *View) transitionLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, tr("转场"), nil)
	id := v.Editor.SelectedID
	item, _ := p.Item(id)
	limit := p.TransitionLimit(id)
	message := ""
	switch {
	case p.Track(item.Track).Locked:
		message = "主轨已锁定"
	case limit < 2:
		message = "请选择与前一段视频相邻的主轨片段"
	case p.TransitionTail(id) < limit:
		message = "左侧余量不足时会定格补帧"
	}
	if message != "" {
		ui.Paragraph(c, tr(message)).Size(11).Color(secondary)
	}
	v.presetLibrary(c, libraryTransition, edit.TransitionKinds, limit < 2 || p.Track(item.Track).Locked, func(kind string) {
		v.openTransition(p, id, kind)
	})
}

func (v *View) filterLibrary(c *ui.Context, p edit.Project) {
	libraryHeading(c, tr("滤镜"), nil)
	item, ok := p.Item(v.Editor.SelectedID)
	disabled := !ok || item.Kind != "" || p.Track(item.Track).Locked
	v.presetLibrary(c, libraryFilter, edit.Filters, disabled, func(kind string) {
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
	libraryHeading(c, tr("特效"), nil)
	v.presetLibrary(c, libraryEffect, edit.Effects, p.Length() == 0, v.Editor.AddEffect)
}

func (v *View) libraryTile(c *ui.Context, name, label string, glyph *icon.Icon, disabled bool, action func()) {
	v.actionBox(c, name, disabled, toolSolid, func(ink color.NRGBA) {
		ui.Icon(c, glyph).Size(21).Color(ink)
		ui.Text(c, tr(label)).Size(11).Strong().Color(ink)
	}, action, layout.H(64), layout.Grow(1), layout.Basis(0), layout.Center(), layout.Gap(5))
}

func drawGlyph(l *paint.List, glyph *icon.Icon, x, y, size float32, col color.NRGBA) {
	icon.DrawWith(l, glyph, geom.R(x, y, size, size), col, icon.DrawOpts{})
}

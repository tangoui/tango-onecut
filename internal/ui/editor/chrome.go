//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image/color"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/input"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/theme"

	"onecut/internal/core/edit"
)

func uiColor(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 255}
}

var (
	backdrop   = uiColor(0x0c0e12)
	panel      = uiColor(0x14171c)
	panelAlt   = uiColor(0x1a1e24)
	raised     = uiColor(0x232831)
	raisedHigh = uiColor(0x2d333d)
	line       = uiColor(0x242a32)
	lineStrong = uiColor(0x343b46)
	stageColor = uiColor(0x0a0b0e)
	foreground = uiColor(0xe9ecf1)
	secondary  = uiColor(0xa6aeba)
	muted      = uiColor(0x6c7582)
	accent     = uiColor(0xf0b43c)
	accentHot  = uiColor(0xffd27a)
	accentInk  = uiColor(0x1d1606)
	accentSoft = color.NRGBA{R: 240, G: 180, B: 60, A: 33}
	success    = uiColor(0x4cc38a)
	snapColor  = uiColor(0x5ee0ff)
	shade      = color.NRGBA{A: 140}
)

const displayFont = "Sora, PingFang SC"

func Theme() *theme.Theme {
	t := theme.AntDesign(theme.Dark(), theme.WithPrimary(accent))
	t.Text, t.TextHeading, t.TextSecondary, t.TextTertiary = foreground, foreground, secondary, muted
	t.TextDisabled, t.TextOnPrimary = muted, accentInk
	t.BgLayout, t.BgContainer, t.BgElevated = backdrop, panelAlt, panel
	t.BgTextHover, t.BgTextActive, t.BgContainerDisabled = raised, raisedHigh, panel
	t.Border, t.BorderSecondary, t.Split = lineStrong, line, line
	t.Fill, t.FillSecondary, t.FillTertiary, t.FillQuaternary = raisedHigh, raised, panelAlt, panelAlt
	t.SecondaryBg, t.SecondaryText, t.SecondaryBgHover = raised, foreground, raisedHigh
	t.Primary.Hover, t.FocusRing, t.FocusOutline = accentHot, accent, accent
	t.BgMask = color.NRGBA{R: 5, G: 6, B: 8, A: 168}
	t.ControlHeight, t.ControlHeightSM, t.ControlHeightLG = 30, 26, 38
	t.Radius, t.RadiusSM, t.RadiusLG = 7, 6, 12
	t.FontFamily, t.FontSize, t.FontSizeSM, t.FontWeightStrong = "Manrope, PingFang SC", 13, 12, 700
	t.ButtonFontWeight = 600
	return t.Override(theme.Components{
		Button: theme.ButtonToken{PrimaryColor: accentInk, DefaultBg: raised, DefaultColor: foreground,
			DefaultBorderColor: raised, DefaultHoverBg: raisedHigh, DefaultHoverColor: foreground,
			DefaultHoverBorderColor: raisedHigh},
		Modal: theme.ModalToken{Padding: 18, PaddingBlock: 16, Radius: 14, TitleFontSize: 16, BorderColor: lineStrong},
		Slider: theme.SliderToken{RailSize: 4, RailBg: raisedHigh, RailHoverBg: raisedHigh, TrackBg: accent,
			TrackHoverBg: accentHot, HandleSize: 12, HandleColor: foreground, HandleBg: foreground},
	})
}

type toolStyle uint8

const (
	toolGhost toolStyle = iota
	toolSelected
	toolSolid
	toolPlay
)

func (v *View) tool(c *ui.Context, name string, glyph *icon.Icon, disabled bool, style toolStyle, action func()) {
	ui.Tooltip(c, tr(name), func() {
		size := float32(30)
		if style == toolPlay {
			size = 34
		}
		v.actionBox(c, name, disabled, style, func(ink color.NRGBA) {
			ui.Icon(c, glyph).Size(16).Color(ink)
		}, action, layout.Size(size, size), layout.Center())
	})
}

func (v *View) actionBox(c *ui.Context, name string, disabled bool, style toolStyle, body func(color.NRGBA), action func(), opts ...layout.Option) *ui.Box {
	b := ui.Div(c, opts...).Label(tr(name)).Semantics(a11y.RoleButton, tr(name)).Radius(7)
	ink := secondary
	if disabled {
		b.A11yState(a11y.Disabled)
		ink = muted
	} else {
		interaction := b.Focusable(input.CursorPointer)
		if interaction.Hovered() {
			b.Bg(raised)
			ink = foreground
		}
		if interaction.Focused() {
			b.Border(2, accent)
		}
		if interaction.Clicked {
			v.Dispatch(action)
		}
	}
	switch style {
	case toolSelected:
		b.Bg(accentSoft)
		b.A11yState(a11y.Selected)
		ink = accent
	case toolSolid:
		b.Bg(raised)
		ink = foreground
	case toolPlay:
		b.Bg(foreground).Radius(17)
		ink = backdrop
		if disabled {
			b.Bg(raisedHigh)
			ink = muted
		}
	}
	if disabled && style != toolPlay {
		ink = muted
	}
	b.Body(func() { body(ink) })
	return b
}

func (v *View) primary(c *ui.Context, name string, glyph *icon.Icon, disabled bool, action func()) {
	if ui.Button(c, tr(name)).AutoInsertSpace(false).Primary().Icon(glyph).Disabled(disabled).Clicked() {
		v.Dispatch(action)
	}
}

func brandMark(c *ui.Context, size float32) {
	ui.Image(c, brandImage).Size(size, size)
}

func rule(c *ui.Context) {
	ui.Div(c, layout.H(1)).Bg(line)
}

func (v *View) workspace(c *ui.Context) {
	s := v.Editor.events
	w := c.Size().W - 32
	libW, inspW := max(250, w*.23), max(272, w*.24)
	height := c.Size().H - 24
	if w < 1000 {
		libW, inspW = max(224, w*.25), max(240, w*.28)
	}
	ui.Column(c, func() {
		if !v.CustomCaption {
			v.region(c, "toolbar", func() { v.toolbar(c, v.Editor.Project()) }, s.project, s.status, s.transport)
			rule(c)
		}
		ui.Row(c, func() {
			v.region(c, "library", func() { clear(v.assetTargets); v.library(c, v.Editor.Project(), libW) }, s.library, s.project, s.selection, s.visuals, s.ai)
			ui.Div(c, layout.W(1)).Bg(line)
			v.region(c, "player", func() { v.player(c, v.Editor.Project()) }, s.project, s.transport)
			ui.Div(c, layout.W(1)).Bg(line)
			v.region(c, "inspector", func() { v.inspector(c, v.Editor.Project(), inspW) }, s.project, s.selection, s.inspector)
		}, layout.Grow(1), layout.MinH(0))
		rule(c)
		v.region(c, "timeline", func() { v.timeline(c, v.Editor.Project(), max(132, height*.39)) }, s.project, s.selection, s.zoom, s.ai)
		v.region(c, "status", func() { v.status(c) }, s.status, s.transport)
	}, layout.Fill()).Bg(panel).Border(1, line).Radius(12).Clip()
}

func (v *View) toolbar(c *ui.Context, p edit.Project) {
	ui.Row(c, func() {
		v.toolbarProject(c, p)
		ui.Spacer(c)
		v.toolbarActions(c, p, c.Size().W)
	}, layout.H(45), layout.Middle(), layout.PadVH(0, 10), layout.Gap(8))
}

func (v *View) caption(c *ui.Context, home bool) {
	tk := c.Theme.Components.TitleBar
	tk.Height, tk.Bg, tk.BorderColor, tk.PaddingInline = 45, panel, line, 8
	ui.ConfigProvider(c).Components(theme.Components{TitleBar: tk}).Body(func() {
		bar := ui.TitleBar(c).Controls(ui.WindowControlsCaption).Layout(layout.Shrink(0))
		if home {
			bar.Menu(func() { brandMark(c, 24); ui.Text(c, AppName).Strong() })
			return
		}
		p := v.Editor.Project()
		bar.Menu(func() { v.toolbarProject(c, p) }).Tools(func() {
			v.toolbarActions(c, p, c.Size().W-150)
		})
	})
}

func (v *View) toolbarProject(c *ui.Context, p edit.Project) {
	e := v.Editor
	v.actionBox(c, tr("首页"), e.Exporting(), toolGhost, func(ink color.NRGBA) {
		ui.Icon(c, lucide.ChevronLeft).Size(16).Color(ink)
		ui.Text(c, tr("首页")).Color(ink).Strong()
	}, func() {
		e.Pause()
		e.stopAudition()
		v.rememberCover(p)
		v.homeOpen = true
	}, layout.Dir(layout.Row), layout.H(30), layout.PadVH(0, 8), layout.Center(), layout.Gap(4))
	brandMark(c, 24)
	v.nameField(c, p, true)
	saved := e.Status == "已保存" || e.Status == "已从上一版草稿恢复"
	if v.CustomCaption && c.Size().W < 1040 {
		return
	}
	if saved {
		ui.Div(c, layout.Size(6, 6)).Radius(3).Bg(success)
		ui.Text(c, tr("已保存到本地")).Size(12).Color(muted)
	} else if e.Status != "" {
		ui.Div(c, layout.Size(6, 6)).Radius(3).Bg(accent)
		ui.Text(c, tr(e.Status)).Size(12).Color(secondary).Ellipsis().Layout(layout.MaxW(180))
	}
}

func (v *View) toolbarActions(c *ui.Context, p edit.Project, available float32) {
	e := v.Editor
	v.languageSelect(c, 106)
	if available >= 1100 {
		ui.Row(c, func() { ui.Text(c, tr("导出无水印 · AI 本地运行")).Size(11).Strong().Color(accent) },
			layout.PadVH(3, 9), layout.Middle()).Bg(accentSoft).Radius(12)
	}
	v.tool(c, tr("保存"), lucide.Save, false, toolGhost, func() { e.SetError(e.Save()) })
	v.tool(c, tr("另存为"), lucide.CopyPlus, e.Exporting(), toolGhost, func() { v.Choose(SaveDraftAs) })
	if available < 960 {
		v.tool(c, tr("快捷键"), lucide.Keyboard, false, toolGhost, func() { field(&v.keysOpen).Set(true) })
	} else {
		v.actionBox(c, tr("快捷键"), false, toolGhost, func(ink color.NRGBA) {
			ui.Icon(c, lucide.Keyboard).Size(15).Color(ink)
			ui.Text(c, tr("快捷键")).Size(12).Strong().Color(ink)
		}, func() { field(&v.keysOpen).Set(true) }, layout.Dir(layout.Row), layout.H(30), layout.PadVH(0, 9), layout.Center(), layout.Gap(5))
	}
	v.primary(c, tr("导出"), lucide.Upload, e.Length == 0 || e.Exporting(), func() {
		e.Pause()
		field(&v.exportName).Set(p.Name)
		field(&v.exportOpen).Set(true)
	})
}

func ratioLabel(p edit.Project) string {
	if p.Ratio == "" {
		return string(edit.Wide)
	}
	return string(p.Ratio)
}

func (v *View) player(c *ui.Context, p edit.Project) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Row(c, func() {
			ui.Text(c, tr("播放器")).Size(12).Strong().Color(secondary)
			w, h := p.Ratio.Dimensions(1080)
			ui.Text(c, fmt.Sprintf("%d×%d · 30 fps", w, h)).Size(11).Color(muted)
			ui.Spacer(c)
			ratio := ui.NewSignal(ratioLabel(p))
			if selectControl(c, ratio, ui.Opts("16:9", "9:16", "1:1", "4:3")).Size(ui.Small).Width(76).A11yLabel(tr("画幅")).Changed() {
				e.Ratio(edit.Ratio(ratio.Peek()))
			}
		}, layout.H(33), layout.Middle(), layout.PadVH(0, 10), layout.Gap(8))
		rule(c)
		v.region(c, "preview", func() { v.canvas(c) }, e.events.head, e.events.frame, e.events.selection, e.events.visuals)
		rule(c)
		ui.Row(c, func() {
			ui.Row(c, func() {
				v.region(c, "timecode", func() { ui.Text(c, timecode(e.Head)).Size(11).FontFamily("JetBrains Mono, Menlo").Color(accent) }, e.events.head)
				ui.Text(c, " / "+timecode(e.Length)).Size(11).FontFamily("JetBrains Mono, Menlo").Color(muted)
			}, layout.Grow(1), layout.Basis(0), layout.Middle())
			v.tool(c, tr("上一帧"), lucide.SkipBack, e.Length == 0, toolGhost, func() { e.Seek(e.Head - 1) })
			label, glyph := "播放", lucide.Play
			if e.Playing() {
				label, glyph = "暂停", lucide.Pause
			}
			v.tool(c, label, glyph, !e.ReadyToPlay(), toolPlay, e.PlayPause)
			v.tool(c, tr("下一帧"), lucide.SkipForward, e.Length == 0, toolGhost, func() { e.Seek(e.Head + 1) })
			ui.Row(c, func() {
				quality := "流畅"
				if e.PreviewShort == 1080 {
					quality = "全画质"
				}
				choice := ui.NewSignal(quality)
				if selectControl(c, choice, ui.Opts("流畅", "全画质")).Size(ui.Small).Width(96).A11yLabel(tr("预览画质")).Changed() {
					short := 360
					if choice.Peek() == "全画质" {
						short = 1080
					}
					e.Quality(short)
				}
			}, layout.Grow(1), layout.Basis(0), layout.End(), layout.Middle())
		}, layout.H(45), layout.Middle(), layout.PadVH(0, 10), layout.Gap(6))
	}, layout.Grow(1), layout.MinW(0)).Clip()
}

func (v *View) status(c *ui.Context) {
	e := v.Editor
	if e.Status != v.statusSeen {
		v.statusSeen, v.statusUntil = e.Status, c.Now().Add(4*time.Second)
	}
	if !e.Exporting() && e.Status != "" && e.Status != "已保存" && c.Now().Before(v.statusUntil) {
		c.WakeAt(v.statusUntil)
		ui.Row(c, func() {
			ui.Text(c, tr(e.Status)).Size(12).Ellipsis()
		}, layout.Abs(12, layout.Unset, 12, 10), layout.Center(), layout.H(28)).Bg(raisedHigh).Radius(8)
	}
}

func lineRight(b *ui.Box) {
	b.PaintOver(func(l *paint.List, r geom.Rect) {
		l.Fill(geom.R(r.Right()-1, r.Y, 1, r.H), geom.Radii{}, line)
	})
}

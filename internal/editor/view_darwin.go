//go:build darwin && cgo

package editor

import (
	"fmt"
	"image/color"
	"path/filepath"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/theme"
)

type FileAction uint8

const (
	NewDraft FileAction = iota
	OpenDraft
	ImportVideo
	ExportVideo
)

type View struct {
	Editor       *Controller
	Pick         func(FileAction) (string, error)
	LastDrawnSeq uint64
	Stage        geom.Rect
}

var (
	backdrop   = color.NRGBA{R: 12, G: 14, B: 18, A: 255}
	panel      = color.NRGBA{R: 22, G: 25, B: 30, A: 255}
	stageColor = color.NRGBA{R: 8, G: 9, B: 12, A: 255}
	accent     = color.NRGBA{R: 240, G: 180, B: 60, A: 255}
	track      = color.NRGBA{R: 48, G: 66, B: 79, A: 255}
	selection  = color.NRGBA{R: 94, G: 76, B: 42, A: 255}
)

func Theme() *theme.Theme {
	return theme.AntDesign(theme.Dark(), theme.WithPrimary(accent))
}

func (v *View) Choose(action FileAction) {
	e := v.Editor
	e.Pause()
	path, err := v.Pick(action)
	if err != nil {
		e.SetError(err)
		return
	}
	if path == "" {
		return
	}
	switch action {
	case NewDraft:
		err = e.NewDraft(path)
	case OpenDraft:
		err = e.OpenDraft(path)
	case ImportVideo:
		err = e.Import(path)
	case ExportVideo:
		e.StartExport(path)
	}
	e.SetError(err)
}

func timecode(frame int) string {
	return fmt.Sprintf("%02d:%02d:%02d:%02d", frame/108000, frame/1800%60, frame/30%60, frame%30)
}

func button(c *ui.Context, name string, glyph *icon.Icon, disabled bool, action func()) {
	if ui.Button(c, name).Icon(glyph).Disabled(disabled).Clicked() {
		action()
		c.Invalidate()
	}
}

func (v *View) Page(c *ui.Context) {
	e := v.Editor
	e.Poll()
	if e.Playing() || e.Exporting() {
		c.WakeAt(c.Now().Add(12 * time.Millisecond))
	}
	ui.Column(c, func() {
		v.toolbar(c)
		ui.Row(c, func() {
			v.library(c)
			v.player(c)
			v.inspector(c)
		}, layout.Grow(1), layout.Gap(2))
		v.timeline(c)
		if e.Exporting() {
			ui.Row(c, func() {
				ui.Text(c, "正在导出 MP4")
				ui.Progress(c, float64(e.Progress())).Color(accent).Layout(layout.Grow(1))
				button(c, "取消导出", lucide.X, false, e.CancelExport)
			}, layout.Middle(), layout.PadVH(7, 14), layout.Gap(10)).Bg(panel)
		}
		ui.Row(c, func() { ui.Text(c, e.Status) }, layout.PadVH(5, 14), layout.H(31)).Bg(panel)
	}, layout.Fill(), layout.Gap(2)).Bg(backdrop)
}

func (v *View) toolbar(c *ui.Context) {
	e := v.Editor
	ui.Row(c, func() {
		button(c, "新建草稿", lucide.Plus, e.Exporting(), func() { v.Choose(NewDraft) })
		button(c, "打开草稿", lucide.FolderOpen, e.Exporting(), func() { v.Choose(OpenDraft) })
		button(c, "保存", lucide.Save, e.DraftPath() == "", func() { e.SetError(e.Save()) })
		ui.Spacer(c)
		if name := e.Project().Name; name != "" {
			ui.Text(c, name)
		}
		ui.Spacer(c)
		if ui.Button(c, "导出").Primary().Icon(lucide.Download).Disabled(e.Length == 0 || e.Exporting()).Clicked() {
			v.Choose(ExportVideo)
			c.Invalidate()
		}
	}, layout.H(54), layout.PadVH(8, 12), layout.Gap(8), layout.Middle()).Bg(panel)
}

func (v *View) library(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Text(c, "素材")
		button(c, "导入视频", lucide.Film, e.DraftPath() == "" || e.Source != "", func() { v.Choose(ImportVideo) })
		if e.Source != "" {
			ui.Paragraph(c, filepath.Base(e.Source))
			ui.Text(c, timecode(e.Project().SourceFrames))
		}
	}, layout.W(174), layout.Pad(12), layout.Gap(12)).Clip().Bg(panel)
}

func (v *View) inspector(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Text(c, "属性")
		if e.Selected < 0 {
			return
		}
		clip := e.Project().Clips[e.Selected]
		ui.Text(c, "片段")
		ui.Text(c, fmt.Sprintf("入点  %s", timecode(clip.In)))
		ui.Text(c, fmt.Sprintf("出点  %s", timecode(clip.Out)))
		ui.Text(c, fmt.Sprintf("时长  %s", timecode(clip.Out-clip.In)))
	}, layout.W(172), layout.Pad(12), layout.Gap(10)).Bg(panel)
}

func (v *View) player(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Row(c, func() {
			ui.Text(c, "播放器")
			ui.Spacer(c)
			if e.ProxyReady {
				ui.Text(c, "代理就绪")
			}
		}, layout.H(34), layout.Middle(), layout.PadVH(0, 10))
		ui.Div(c, layout.Grow(1)).Bg(stageColor).Clip().Paint(func(list *paint.List, r geom.Rect) {
			if e.Picture == nil {
				v.Stage = geom.Rect{}
				return
			}
			w, h := min(r.W, r.H*16/9), min(r.H, r.W*9/16)
			v.Stage = geom.R(r.X+(r.W-w)/2, r.Y+(r.H-h)/2, w, h)
			list.DrawImage(e.Picture, v.Stage, geom.Radii{})
			v.LastDrawnSeq = e.PictureSeq
		})
		ui.Row(c, func() {
			ui.Text(c, timecode(e.Head)+" / "+timecode(e.Length))
			ui.Spacer(c)
			button(c, "上一帧", lucide.SkipBack, e.Length == 0, func() { e.Seek(e.Head - 1) })
			label, glyph := "播放", lucide.Play
			if e.Playing() {
				label, glyph = "暂停", lucide.Pause
			}
			button(c, label, glyph, !e.ReadyToPlay(), e.PlayPause)
			button(c, "下一帧", lucide.SkipForward, e.Length == 0, func() { e.Seek(e.Head + 1) })
		}, layout.H(44), layout.Middle(), layout.PadVH(0, 10), layout.Gap(7))
	}, layout.Grow(1)).Bg(panel)
}

func (v *View) timeline(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Row(c, func() {
			button(c, "撤销", lucide.Undo2, !e.CanUndo(), e.Undo)
			button(c, "重做", lucide.Redo2, !e.CanRedo(), e.Redo)
			button(c, "分割", lucide.Scissors, e.Selected == -1, e.Split)
			button(c, "删除", lucide.Trash2, e.Selected == -1, e.Delete)
			ui.Spacer(c)
			ui.Text(c, "主轨")
		}, layout.Middle(), layout.Gap(8))
		at := float64(e.Head)
		if ui.Slider(c, &at, 0, float64(max(1, e.Length-1))).Step(1).A11yLabel("播放头").Disabled(e.Length == 0).Changed() {
			e.Seek(int(at))
			c.Invalidate()
		}
		ui.Div(c, layout.H(38)).Bg(stageColor).Paint(func(l *paint.List, r geom.Rect) {
			if e.Length == 0 {
				return
			}
			x := r.X
			for i, clip := range e.Project().Clips {
				w := r.W * float32(clip.Out-clip.In) / float32(e.Length)
				bg := track
				if i == e.Selected {
					bg = selection
				}
				l.Fill(geom.R(x, r.Y+2, max(0, w-2), r.H-4), geom.Rad(4), bg)
				x += w
			}
			px := r.X + (r.W-1)*float32(e.Head)/float32(max(1, e.Length-1))
			l.Line(geom.Pt(px, r.Y), geom.Pt(px, r.Bottom()), 2, accent)
		})
	}, layout.H(124), layout.PadVH(6, 14), layout.Gap(4)).Bg(panel)
}

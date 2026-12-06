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

	"yijian/internal/edit"
)

type FileAction uint8

const (
	NewDraft FileAction = iota
	OpenDraft
	ImportVideo
	ExportVideo
	RelinkVideo
	ImportMusic
	ImportSpeechModel
	ExportSubtitles
)

type View struct {
	Editor       *Controller
	Pick         func(FileAction) (string, error)
	PickVideos   func() ([]string, error)
	LastDrawnSeq uint64
	Stage        geom.Rect
	relinkAsset  int
	timelineUI   trackView
	snapOff      bool
	inspectorUI  appearanceDialog
	exportOpen   bool
	exportShort  int
	canvasDrag   canvasGesture
	canvasBox    geom.Rect
	aiOpen       bool
	aiLocale     string
	captionEdit  *captionEdit
	matteEdit    *matteEdit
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
	if action == ImportVideo && v.PickVideos != nil {
		paths, err := v.PickVideos()
		if err == nil {
			err = e.ImportVideos(paths)
		}
		e.SetError(err)
		return
	}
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
		e.StartExportSize(path, max(720, v.exportShort))
	case RelinkVideo:
		err = e.Relink(v.relinkAsset, path)
	case ImportMusic:
		err = e.AddMusic(path)
	case ImportSpeechModel:
		e.importSpeech(path)
	case ExportSubtitles:
		err = e.exportCaptions(path)
		if err == nil {
			e.aiStatus = "SRT 已导出"
		}
	}
	if err == nil && (action == NewDraft || action == OpenDraft) {
		v.timelineUI = trackView{}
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
	if e.Playing() || e.Exporting() || e.aiJob != nil || e.audition != nil {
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
	v.dialogs(c)
	v.localAI(c)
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
			e.Pause()
			if v.exportShort == 0 {
				v.exportShort = 1080
			}
			v.exportOpen = true
			c.Invalidate()
		}
	}, layout.H(54), layout.PadVH(8, 12), layout.Gap(8), layout.Middle()).Bg(panel)
}

func (v *View) library(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Text(c, "素材")
		button(c, "导入视频", lucide.Film, e.DraftPath() == "", func() { v.Choose(ImportVideo) })
		button(c, "导入配乐", lucide.Music, e.DraftPath() == "", func() { v.Choose(ImportMusic) })
		button(c, "本地 AI", lucide.Sparkles, e.DraftPath() == "", func() { v.aiOpen = true })
		ui.Row(c, func() {
			button(c, "文字", lucide.Type, e.DraftPath() == "", func() { e.AddOverlay(edit.TextItem, "新文字") })
			button(c, "贴纸", lucide.Star, e.DraftPath() == "", func() { e.AddOverlay(edit.StickerItem, "star") })
		}, layout.Gap(3))
		ui.Scroll(c, func() {
			for _, a := range e.Project().Assets {
				ui.Column(c, func() {
					if visual := e.Visuals[a.ID]; visual != nil && len(visual.Thumbs) > 0 {
						ui.Div(c, layout.H(48)).Clip().Paint(func(l *paint.List, r geom.Rect) {
							w := min(r.W, r.H*16/9)
							l.DrawImage(visual.Thumbs[0], geom.R(r.X, r.Y, w, r.H), geom.Radii{})
						})
					}
					ui.Paragraph(c, filepath.Base(a.Path))
					if a.Check() != nil {
						button(c, "重定位", lucide.FolderOpen, false, func() { v.relinkAsset = a.ID; v.Choose(RelinkVideo) })
					} else if !a.Audio {
						button(c, "添加到主轨", lucide.Plus, false, func() { e.AddClip(a.ID) })
					}
				}, layout.Gap(4), layout.Pad(4))
			}
		}, layout.Grow(1))
	}, layout.W(174), layout.Pad(12), layout.Gap(12)).Clip().Bg(panel)
}

func (v *View) inspector(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Text(c, "属性")
		clip, ok := e.Project().Item(e.SelectedID)
		if !ok {
			return
		}
		a, _ := e.Project().Asset(clip.Asset)
		label := clip.Text
		if clip.Asset != 0 {
			label = filepath.Base(a.Path)
		}
		ui.Paragraph(c, label)
		ui.Text(c, fmt.Sprintf("入点  %s", timecode(clip.In)))
		if !clip.Frozen {
			ui.Text(c, fmt.Sprintf("出点  %s", timecode(clip.In+clip.Duration)))
		}
		ui.Text(c, fmt.Sprintf("时长  %s", timecode(clip.Duration)))
		button(c, "编辑属性", lucide.SlidersHorizontal, false, func() { v.openAppearance(clip) })
		if clip.Matte.Key != "" {
			button(c, "遮罩参数", lucide.SlidersHorizontal, false, func() {
				v.matteEdit = &matteEdit{clip.ID, clip.Matte}
			})
			button(c, "移除遮罩", lucide.Eraser, false, func() { e.setMatte(clip.ID, edit.Matte{}) })
		}
		if clip.Track > 0 {
			label := "绑定主轨"
			if clip.Anchor != 0 {
				label = "解除绑定"
			}
			button(c, label, lucide.Link, false, e.Bind)
		}
	}, layout.W(172), layout.Pad(12), layout.Gap(10)).Bg(panel)
}

func (v *View) player(c *ui.Context) {
	e := v.Editor
	ui.Column(c, func() {
		ui.Row(c, func() {
			ui.Text(c, "播放器")
			ui.Spacer(c)
			ratio := string(e.Project().Ratio)
			if ratio == "" {
				ratio = string(edit.Wide)
			}
			if ui.Select(c, &ratio, ui.Opts("16:9", "9:16", "1:1", "4:3")).Width(82).A11yLabel("画幅").Changed() {
				e.Ratio(edit.Ratio(ratio))
			}
			quality := "流畅"
			if e.PreviewShort == 1080 {
				quality = "全画质"
			}
			if ui.Select(c, &quality, ui.Opts("流畅", "全画质")).Width(88).A11yLabel("预览画质").Changed() {
				short := 360
				if quality == "全画质" {
					short = 1080
				}
				e.Quality(short)
			}
		}, layout.H(34), layout.Middle(), layout.PadVH(0, 10))
		v.canvas(c)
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
	p := e.Project()
	a, selected := p.Item(e.SelectedID)
	ui.Column(c, func() {
		ui.Row(c, func() {
			button(c, "撤销", lucide.Undo2, !e.CanUndo(), e.Undo)
			button(c, "重做", lucide.Redo2, !e.CanRedo(), e.Redo)
			button(c, "分割", lucide.Scissors, !selected, e.Split)
			button(c, "删除", lucide.Trash2, !selected, e.Delete)
			button(c, "定格", lucide.Snowflake, !selected || a.Frozen || a.Kind != "", e.Freeze)
			edge, _ := p.Transition(a.ID)
			button(c, "叠化", lucide.Blend, !selected || p.TransitionLimit(a.ID) < 2, func() {
				v.inspectorUI = appearanceDialog{id: a.ID, transition: true, maxFrames: p.TransitionLimit(a.ID), frames: edge.Frames}
				if edge.Frames == 0 {
					v.inspectorUI.frames = min(15, v.inspectorUI.maxFrames)
				}
			})
			ui.Spacer(c)
			magnet := p.Magnet
			if ui.Checkbox(c, "主轨磁吸", &magnet).Changed() {
				e.SetMagnet(magnet)
			}
			snap := !v.snapOff
			if ui.Checkbox(c, "吸附", &snap).Changed() {
				v.snapOff = !snap
			}
			button(c, "增轨", lucide.Plus, p.Lanes == 0 || p.Lanes >= edit.MaxLanes, e.AddLane)
		}, layout.Middle(), layout.Gap(8))
		at := float64(e.Head)
		if ui.Slider(c, &at, 0, float64(max(1, e.Length-1))).Step(1).A11yLabel("播放头").Disabled(e.Length == 0).Changed() {
			e.Seek(int(at))
			c.Invalidate()
		}
		v.trackCanvas(c, p)
	}, layout.PadVH(6, 14), layout.Gap(4)).Bg(panel)
}

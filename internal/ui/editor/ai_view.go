//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image/color"
	"slices"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/apptext"
	"onecut/internal/core/edit"
)

type fillerForm struct {
	Open bool
	Text string
}

func (v *View) fillerText() *ui.Signal[string] {
	return ui.Field(field(&v.filler), func(f *fillerForm) *string { return &f.Text })
}

func (v *View) fillerVisible() *ui.Signal[bool] {
	return ui.Field(field(&v.filler), func(f *fillerForm) *bool { return &f.Open })
}

type captionEdit struct {
	index             int
	original, caption edit.Caption
}

type captionTrackEdit struct {
	original, style edit.CaptionStyle
}
type matteEdit struct {
	id    int
	matte edit.Matte
}

// Resource settings share the AI rail but never dispatch a job.
const aiResources aiKind = "resources"

func (v *View) matteDialog(c *ui.Context) {
	e := v.Editor
	if d := v.matteEdit; d != nil {
		open := ui.NewSignal(true)
		m := ui.Modal(c, open, tr("遮罩参数")).Centered().Width(420).OkText(tr("应用遮罩")).CancelText(tr("取消")).Body(func() {
			ui.Column(c, func() {
				v.number(c, tr("抠像强度 %"), &d.matte.Strength, 0, 100)
				v.number(c, tr("边缘柔化 %"), &d.matte.Feather, 0, 100)
			}, layout.Gap(10))
		})
		if m.Ok() {
			e.setMatte(d.id, d.matte)
			v.matteEdit = nil
		}
		if !open.Peek() {
			v.matteEdit = nil
		}
	}
}

func (v *View) startAI(kind aiKind) {
	v.libraryTab, v.aiFocus = libraryAI, kind
	if v.aiLocale == "" {
		v.aiLocale = "zh-CN"
	}
	v.Editor.runAI(kind, v.aiLocale)
}

func (v *View) localAI(c *ui.Context, p edit.Project) {
	e := v.Editor
	if v.aiLocale == "" {
		v.aiLocale = "zh-CN"
	}
	if v.aiFocus == "" {
		v.aiFocus = aiSubtitle
	}
	libraryHeading(c, tr("AI 工具"), func() {
		v.tool(c, tr("关闭 AI 面板"), lucide.X, false, toolGhost, func() { v.setLibrary(libraryMedia) })
	})
	tasks := []struct {
		kind       aiKind
		tab, label string
		glyph      *icon.Icon
	}{
		{aiSubtitle, "字幕", "识别字幕", lucide.Subtitles},
		{aiSilence, "停顿", "检测停顿", lucide.AudioLines},
		{aiSpeech, "口误", "检测口误", lucide.Scissors},
		{aiLyrics, "歌词", "识别歌词", lucide.Music},
		{aiMatte, "抠像", "人像抠像", lucide.ScanFace},
		{aiResources, "资源", "", lucide.FolderOpen},
	}
	columns := len(tasks)
	if apptext.IsEnglish() {
		columns = 2
	}
	ui.Column(c, func() {
		for group := range slices.Chunk(tasks, columns) {
			ui.Row(c, func() {
				for _, task := range group {
					style := toolGhost
					if v.aiFocus == task.kind {
						style = toolSelected
					}
					v.actionBox(c, joinLabel(tr(task.tab), tr("工具")), false, style, func(ink color.NRGBA) {
						ui.Text(c, tr(task.tab)).Ellipsis().Size(11).Strong().Color(ink)
					}, func() { v.aiFocus = task.kind }, layout.Grow(1), layout.Basis(0), layout.MinW(0), layout.H(24), layout.Center())
				}
			}, layout.Gap(3))
		}
	}, layout.Gap(3), layout.Pad(3)).Bg(panelAlt).Radius(8)
	if v.aiFocus == aiResources && e.aiJob == nil {
		v.modelSettings(c)
		if e.aiStatus != "" {
			ui.Paragraph(c, tr(e.aiStatus)).Size(11.5).Color(secondary)
		}
		return
	}
	if v.aiFocus == aiSpeech && e.speechReview != nil && len(e.speechReview.rows) > 0 && e.aiJob == nil {
		v.speechControls(c)
		if e.aiStatus != "" {
			ui.Paragraph(c, tr(e.aiStatus)).Size(11.5).Color(secondary)
		}
		return
	}
	item, valid := p.Item(e.SelectedID)
	eligible := item.Kind == ""
	if v.aiFocus == aiLyrics {
		eligible = item.Kind == edit.MusicItem
	}
	disabled := e.aiJob != nil || !valid || !eligible || item.Frozen || p.Track(item.Track).Locked
	ui.Column(c, func() {
		for _, task := range tasks {
			if task.kind == v.aiFocus && task.kind != aiResources {
				ui.Row(c, func() {
					ui.Icon(c, task.glyph).Size(19).Color(accent)
					ui.Text(c, tr(task.label)).Strong()
				}, layout.Middle(), layout.Gap(9))
				if task.kind == aiSubtitle || task.kind == aiLyrics || task.kind == aiSpeech {
					label := map[aiKind]string{aiSubtitle: "字幕语言", aiLyrics: "歌词语言", aiSpeech: "口误识别语言"}[task.kind]
					draft := ui.NewSignal(v.aiLocale)
					if selectControl(c, draft, ui.Opts("zh-CN", "en-US")).Size(ui.Small).A11yLabel(tr(label)).Changed() {
						v.aiLocale = draft.Peek()
						e.events.ai.Notify()
					}
				}
				if task.kind == aiSpeech {
					v.button(c, tr("编辑口误词表"), lucide.Pencil, e.aiJob != nil, func() {
						text := defaultFillers
						if p.Fillers != nil {
							text = *p.Fillers
						}
						field(&v.filler).Set(fillerForm{Open: true, Text: text})
					})
				}
				v.primary(c, task.label, nil, disabled, func() { v.startAI(task.kind) })
			}
		}
		if job := e.aiJob; job != nil {
			e.events.aiProgress.Get(c)
			indicator := ui.Progress(c, float64(job.progress.Load())).Color(accent)
			if job.phase.Load() {
				indicator.Indeterminate().HideInfo()
			}
			v.button(c, tr("取消任务"), lucide.X, false, e.stopAI)
		} else if e.aiStatus != "" {
			ui.Paragraph(c, tr(e.aiStatus)).Size(11.5).Color(secondary)
			if e.aiLast == v.aiFocus {
				v.button(c, tr("重试"), lucide.RefreshCw, disabled, func() { v.startAI(e.aiLast) })
			}
		}
	}, layout.Pad(11), layout.Gap(8)).Bg(panelAlt).Radius(10).Border(1, line)
	switch v.aiFocus {
	case aiSubtitle:
		v.captionControls(c, p)
	case aiSilence:
		v.pauseControls(c)
	case aiLyrics:
		v.lyricControls(c, p)
	case aiMatte:
		ui.Paragraph(c, tr("遮挡或快速运动时可能漏抠、闪烁。")).Size(11.5).Color(muted)
	}
}

func (v *View) fillerDialog(c *ui.Context) {
	if !v.fillerVisible().Get(c) {
		return
	}
	m := ui.Modal(c, v.fillerVisible(), tr("编辑口误词表")).Centered().Width(480).OkText(tr("保存词表")).CancelText(tr("取消")).Body(func() {
		ui.Input(c, v.fillerText()).A11yLabel(tr("口误词表")).Changed()
	})
	if m.Ok() && v.Editor.history != nil {
		e := v.Editor
		if len(v.fillerText().Peek()) > 4096 {
			e.aiStatus = "口误词表过长"
		} else if e.history.SetFillers(v.fillerText().Peek()) {
			e.speechReview = nil
			e.edited()
		}
	}
}

func (v *View) speechControls(c *ui.Context) {
	e := v.Editor
	r := e.speechReview
	if r == nil || len(r.rows) == 0 {
		return
	}
	ui.Text(c, tr("口误候选")).Strong()
	v.button(c, tr("确认剪除已勾选口误"), lucide.Check, !slices.Contains(r.use, true), e.applySpeech)
	ui.Row(c, func() {
		v.tool(c, tr("停止试听"), lucide.Square, e.audition == nil, toolGhost, e.stopAudition)
		v.button(c, tr("返回检测设置"), lucide.RotateCcw, false, func() {
			e.stopAudition()
			e.speechReview = nil
			e.aiStatus = ""
		})
	}, layout.Middle(), layout.Gap(5))
	for i, row := range r.rows {
		ui.Key(c, i, func() {
			ui.Row(c, func() {
				kind := "填充词"
				if row.Repeated {
					kind = "重复"
				}
				label := fmt.Sprintf("%s %s %s – %s", kind, row.Text, timecode(row.Start), timecode(row.End))
				if checked := ui.NewSignal(r.use[i]); ui.Checkbox(c, "", checked).A11yLabel(tr(label)).Changed() {
					r.use[i] = checked.Peek()
					v.Editor.events.ai.Notify()
				}
				ui.Column(c, func() {
					ui.Text(c, row.Text).Ellipsis()
					ui.Text(c, timecode(row.Start)+" · "+kind).Size(10.5).Color(muted)
				}, layout.Grow(1), layout.MinW(0))
				v.tool(c, fmt.Sprintf(tr("试听口误 %d"), i+1), lucide.Volume2, false, toolGhost, func() { e.playReviewCandidate(&r.pauseReview, i) })
			}, layout.Middle(), layout.Gap(4))
		})
	}
}

func (v *View) lyricControls(c *ui.Context, p edit.Project) {
	e := v.Editor
	locked := p.Track(edit.LyricsTrack).Locked
	ui.Text(c, fmt.Sprintf(tr("歌词 %d"), len(p.Lyrics))).Strong().Size(12)
	for i, lyric := range p.Lyrics {
		ui.Key(c, i, func() {
			ui.Row(c, func() {
				ui.Text(c, lyric.Text).Size(11.5).Ellipsis().Layout(layout.Grow(1), layout.MinW(0))
				v.tool(c, fmt.Sprintf(tr("跳转到歌词 %d"), i+1), lucide.Locate, false, toolGhost, func() { e.Seek(lyric.Start) })
				v.tool(c, fmt.Sprintf(tr("删除歌词 %d"), i+1), lucide.Trash2, locked, toolGhost, func() {
					if e.history.ReplaceLyrics(slices.Delete(slices.Clone(p.Lyrics), i, i+1)) {
						e.edited()
					}
				})
			}, layout.Gap(4), layout.Middle())
		})
	}
}

func (v *View) modelSettings(c *ui.Context) {
	e := v.Editor
	section(c, tr("语音资源"), func() {
		if model := e.aiModel; model != nil {
			ui.Text(c, fmt.Sprintf("%s · %.1f MiB", speechVersion, float64(model.Weights.Bytes)/(1<<20))).Size(11).Color(muted)
			ui.Text(c, "SHA-256").Size(11).Strong().Color(secondary)
			for start := 0; start < len(model.Weights.SHA256); start += 24 {
				ui.Text(c, model.Weights.SHA256[start:min(start+24, len(model.Weights.SHA256))]).
					FontFamily("JetBrains Mono, Menlo").Size(10).Color(muted)
			}
		} else {
			ui.Text(c, tr("可信语音资源不可用")).Size(11).Color(muted)
		}
		v.button(c, tr("导入模型清单"), lucide.FolderOpen, e.aiJob != nil, func() { v.Choose(ImportSpeechModel) })
	})
}

func (v *View) pauseControls(c *ui.Context) {
	e := v.Editor
	r := e.pauseReview
	if r == nil || len(r.candidates) == 0 {
		return
	}
	ui.Text(c, tr("停顿候选"))
	for i, span := range r.candidates {
		ui.Row(c, func() {
			label := timecode(span.Start) + " – " + timecode(span.End)
			if checked := ui.NewSignal(r.use[i]); ui.Checkbox(c, "", checked).A11yLabel(tr(label)).Changed() {
				r.use[i] = checked.Peek()
				v.Editor.events.ai.Notify()
			}
			ui.Text(c, fmt.Sprintf(tr("%.1f–%.1f 秒"), float64(span.Start)/edit.FPS, float64(span.End)/edit.FPS)).Size(11)
			ui.Spacer(c)
			v.tool(c, fmt.Sprintf(tr("试听 %d"), i+1), lucide.Volume2, false, toolGhost, func() { e.playCandidate(i) })
		}, layout.Middle(), layout.Gap(4))
	}
	ui.Column(c, func() {
		v.button(c, tr("停止试听"), lucide.Square, e.audition == nil, e.stopAudition)
		v.button(c, tr("确认剪除已勾选停顿"), lucide.Check, !slices.Contains(r.use, true), e.applyPauses)
	}, layout.Gap(5))
}

func (v *View) captionControls(c *ui.Context, p edit.Project) {
	e := v.Editor
	locked := p.Track(edit.CaptionTrack).Locked
	ui.Row(c, func() {
		ui.Text(c, fmt.Sprintf(tr("字幕 %d"), len(p.Captions))).Strong().Size(12)
		ui.Spacer(c)
		v.tool(c, tr("新建字幕"), lucide.Plus, e.Length == 0 || locked, toolSolid, func() {
			v.captionTrackEdit = nil
			v.captionEdit = &captionEdit{index: -1, caption: edit.Caption{Start: e.Head, End: min(e.Head+90, e.Length)}}
		})
		v.tool(c, tr("编辑字幕轨样式"), lucide.Paintbrush, locked, toolSolid, func() {
			v.captionEdit = nil
			v.captionTrackEdit = &captionTrackEdit{original: p.CaptionStyle, style: p.CaptionAppearance(edit.Caption{})}
		})
		v.tool(c, tr("导出 SRT"), lucide.Download, len(p.Captions) == 0, toolSolid, func() { v.Choose(ExportSubtitles) })
	}, layout.Middle(), layout.Gap(5))
	ui.Row(c, func() {
		v.button(c, tr("导入字幕"), lucide.Import, e.Length == 0 || locked, func() { v.Choose(ImportSubtitles) })
		v.tool(c, tr("批量平移字幕"), lucide.MoveHorizontal, len(p.Captions) == 0 || locked, toolSolid, func() {
			v.captionShiftFrames = 0
			field(&v.captionShiftOpen).Set(true)
		})
	}, layout.Middle(), layout.Gap(4))
	for i, line := range p.Captions {
		ui.Row(c, func() {
			ui.Text(c, line.Text).Size(11.5).Ellipsis().Layout(layout.Grow(1), layout.MinW(0))
			v.tool(c, fmt.Sprintf(tr("编辑字幕 %d"), i+1), lucide.Pencil, locked, toolGhost, func() { v.selectCaption(i, line) })
			v.tool(c, fmt.Sprintf(tr("删除字幕 %d"), i+1), lucide.Trash2, locked, toolGhost, func() {
				e.replaceCaptions(slices.Delete(slices.Clone(p.Captions), i, i+1))
			})
		}, layout.Middle(), layout.Gap(3))
	}
}

func (v *View) captionShiftDialog(c *ui.Context) {
	if !field(&v.captionShiftOpen).Get(c) {
		return
	}
	e := v.Editor
	p := e.Project()
	if len(p.Captions) == 0 || p.Track(edit.CaptionTrack).Locked {
		field(&v.captionShiftOpen).Set(false)
		return
	}
	low, high := -p.Captions[0].Start, p.Length()-p.Captions[len(p.Captions)-1].End
	m := ui.Modal(c, field(&v.captionShiftOpen), tr("批量平移字幕")).Centered().Width(360).OkText(tr("应用")).CancelText(tr("取消")).Body(func() {
		v.number(c, tr("平移帧数"), &v.captionShiftFrames, low, high)
	})
	if m.Ok() && e.history.ShiftCaptions(v.captionShiftFrames) {
		e.edited()
	}
}

func (v *View) selectCaption(index int, line edit.Caption) {
	defer v.Editor.events.inspector.Notify()
	if v.Editor.Project().Track(edit.CaptionTrack).Locked {
		v.Editor.SetError(edit.ErrTrackLocked)
		return
	}
	v.Editor.Pause()
	v.captionTrackEdit = nil
	v.captionEdit = &captionEdit{index: index, original: line, caption: line}
}

func (v *View) captionFields(c *ui.Context, p edit.Project, d *captionEdit) {
	e := v.Editor
	ui.Column(c, func() {
		section(c, tr("内容"), func() {
			draft := ui.NewSignal(d.caption.Text)
			if ui.Input(c, draft).A11yLabel(tr("字幕正文")).Changed() {
				d.caption.Text = draft.Peek()
				v.formChanged()
			}
		})
		v.number(c, tr("开始帧"), &d.caption.Start, 0, max(0, e.Length-1))
		v.number(c, tr("结束帧"), &d.caption.End, 1, max(1, e.Length))
		override := d.caption.Style != (edit.CaptionStyle{})
		v.switchRow(c, tr("覆盖字幕轨样式"), "", override, func(on bool) {
			d.caption.Style = edit.CaptionStyle{}
			if on {
				d.caption.Style = p.CaptionAppearance(edit.Caption{})
			}
		})
		if override {
			v.captionStyleFields(c, &d.caption.Style)
		}
		ui.Row(c, func() {
			v.primary(c, tr("保存字幕"), lucide.Check, false, func() {
				if d.index >= 0 && d.caption == d.original {
					v.captionEdit = nil
					return
				}
				lines := slices.Clone(p.Captions)
				if d.index < 0 {
					lines = append(lines, d.caption)
				} else if d.index < len(lines) {
					lines[d.index] = d.caption
				}
				if e.history.ReplaceCaptions(lines) {
					e.edited()
					v.captionEdit = nil
				} else {
					e.aiStatus = "检查字幕是否为空、重叠或超出范围"
				}
			})
			v.button(c, tr("取消编辑"), lucide.X, false, func() { v.captionEdit = nil })
		}, layout.Gap(8))
	}, layout.Gap(10))
}

func (v *View) captionStyleFields(c *ui.Context, style *edit.CaptionStyle) {
	section(c, tr("字幕位置"), func() {
		v.adjustment(c, tr("字幕水平位置"), &style.X, -100, 100)
		v.adjustment(c, tr("字幕垂直位置"), &style.Y, -100, 100)
	})
	v.typographyFields(c, &style.Text)
}

func (v *View) captionTrackFields(c *ui.Context, d *captionTrackEdit) {
	e := v.Editor
	ui.Column(c, func() {
		v.captionStyleFields(c, &d.style)
		v.primary(c, tr("保存字幕轨样式"), lucide.Check, false, func() {
			if e.history.SetCaptionStyle(d.style, false) {
				e.edited()
			}
			v.captionTrackEdit = nil
		})
		v.button(c, tr("应用样式到所有字幕"), lucide.Copy, false, func() {
			if e.history.SetCaptionStyle(d.style, true) {
				e.edited()
			}
			v.captionTrackEdit = nil
		})
		v.button(c, tr("取消字幕轨样式"), lucide.X, false, func() { v.captionTrackEdit = nil })
	}, layout.Gap(10))
}

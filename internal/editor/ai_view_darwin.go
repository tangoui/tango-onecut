//go:build darwin && cgo

package editor

import (
	"fmt"
	"slices"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"

	"yijian/internal/edit"
)

type captionEdit struct {
	index   int
	caption edit.Caption
}
type matteEdit struct {
	id    int
	matte edit.Matte
}

func (v *View) localAI(c *ui.Context) {
	e := v.Editor
	if d := v.matteEdit; d != nil {
		open := true
		m := ui.Modal(c, &open, "遮罩参数").Centered().Width(420).OkText("应用遮罩").CancelText("取消").Body(func() {
			ui.Column(c, func() {
				number(c, "抠像强度 %", &d.matte.Strength, 0, 100)
				number(c, "边缘柔化 %", &d.matte.Feather, 0, 100)
			}, layout.Gap(10))
		})
		if m.Ok() {
			e.setMatte(d.id, d.matte)
			v.matteEdit = nil
		}
		if !open {
			v.matteEdit = nil
		}
	}
	if !v.aiOpen {
		return
	}
	m := ui.Modal(c, &v.aiOpen, "本地 AI").Centered().Width(620).NoFooter()
	m.Body(func() {
		ui.Column(c, func() {
			if v.aiLocale == "" {
				v.aiLocale = "zh-CN"
			}
			item, valid := e.Project().Item(e.SelectedID)
			disabled := e.aiJob != nil || !valid || item.Kind != "" || item.Frozen
			ui.Row(c, func() {
				ui.Select(c, &v.aiLocale, ui.Opts("zh-CN", "en-US")).Width(100).A11yLabel("字幕语言").Changed()
				button(c, "识别字幕", lucide.Subtitles, disabled, func() { e.runAI(aiSubtitle, v.aiLocale) })
				button(c, "检测停顿", lucide.Scissors, disabled, func() { e.runAI(aiSilence, v.aiLocale) })
				button(c, "人像抠像", lucide.ScanFace, disabled, func() { e.runAI(aiMatte, v.aiLocale) })
			}, layout.Middle(), layout.Gap(8))
			ui.Row(c, func() {
				if model := e.aiModel; model != nil {
					ui.Text(c, fmt.Sprintf("%s · %.1f MiB", speechVersion, float64(model.Weights.Bytes)/(1<<20)))
					ui.Paragraph(c, model.Weights.SHA256)
				} else {
					ui.Text(c, "可信语音资源不可用")
				}
				ui.Spacer(c)
				button(c, "导入模型清单", lucide.FolderOpen, e.aiJob != nil, func() { v.Choose(ImportSpeechModel) })
			}, layout.Middle(), layout.Gap(6))
			if job := e.aiJob; job != nil {
				ui.Row(c, func() {
					ui.Text(c, string(job.kind))
					p := ui.Progress(c, float64(job.progress.Load())).Layout(layout.Grow(1))
					if job.phase.Load() {
						p.Indeterminate().HideInfo()
					}
					button(c, "取消任务", lucide.X, false, e.stopAI)
				}, layout.Middle(), layout.Gap(8))
			} else if e.aiStatus != "" {
				ui.Row(c, func() {
					ui.Paragraph(c, e.aiStatus).Layout(layout.Grow(1))
					if e.aiLast != "" && e.aiLast != aiImport {
						button(c, "重试", lucide.RefreshCw, disabled, func() { e.runAI(e.aiLast, v.aiLocale) })
					}
				}, layout.Middle(), layout.Gap(8))
			}
			v.pauseControls(c)
			v.captionControls(c)
			button(c, "关闭 AI 面板", lucide.X, false, func() { v.aiOpen = false; v.captionEdit = nil; e.stopAudition() })
		}, layout.Gap(12))
	})
	if !v.aiOpen {
		v.captionEdit = nil
		e.stopAudition()
	}
}

func (v *View) pauseControls(c *ui.Context) {
	e := v.Editor
	r := e.pauseReview
	if r == nil || len(r.candidates) == 0 {
		return
	}
	ui.Text(c, "停顿候选")
	ui.Scroll(c, func() {
		for i, span := range r.candidates {
			ui.Row(c, func() {
				ui.Checkbox(c, timecode(span.Start)+" – "+timecode(span.End), &r.use[i]).Changed()
				ui.Spacer(c)
				button(c, fmt.Sprintf("试听 %d", i+1), lucide.Volume2, false, func() { e.playCandidate(i) })
			}, layout.Middle(), layout.Gap(8))
		}
	}, layout.MaxH(156))
	ui.Row(c, func() {
		button(c, "停止试听", lucide.Square, e.audition == nil, e.stopAudition)
		button(c, "确认剪除已勾选停顿", lucide.Check, !slices.Contains(r.use, true), e.applyPauses)
	}, layout.Gap(8))
}

func (v *View) captionControls(c *ui.Context) {
	e := v.Editor
	p := e.Project()
	ui.Row(c, func() {
		ui.Text(c, "字幕")
		ui.Spacer(c)
		button(c, "新建字幕", lucide.Plus, e.Length == 0, func() {
			v.captionEdit = &captionEdit{-1, edit.Caption{Start: e.Head, End: min(e.Head+90, e.Length), Text: ""}}
		})
		ui.Text(c, "抠像限制：遮挡或快速运动时可能漏抠、闪烁。")
		button(c, "导出 SRT", lucide.Download, len(p.Captions) == 0, func() { v.Choose(ExportSubtitles) })
	}, layout.Middle(), layout.Gap(8))
	if d := v.captionEdit; d != nil {
		number(c, "开始帧", &d.caption.Start, 0, max(0, e.Length-1))
		number(c, "结束帧", &d.caption.End, 1, max(1, e.Length))
		ui.Input(c, &d.caption.Text).A11yLabel("字幕正文").Changed()
		ui.Row(c, func() {
			button(c, "保存字幕", lucide.Check, false, func() {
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
			button(c, "取消编辑", lucide.X, false, func() { v.captionEdit = nil })
		}, layout.Gap(8))
		return
	}
	if len(p.Captions) == 0 {
		return
	}
	ui.Scroll(c, func() {
		for i, line := range p.Captions {
			ui.Row(c, func() {
				ui.Text(c, timecode(line.Start))
				ui.Paragraph(c, line.Text).Layout(layout.Grow(1))
				button(c, fmt.Sprintf("编辑字幕 %d", i+1), lucide.Pencil, false, func() { v.captionEdit = &captionEdit{i, line} })
				button(c, fmt.Sprintf("删除字幕 %d", i+1), lucide.Trash2, false, func() {
					e.replaceCaptions(slices.Delete(slices.Clone(p.Captions), i, i+1))
				})
			}, layout.Middle(), layout.Gap(6))
		}
	}, layout.MaxH(140))
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type encoderProbe struct {
	settings [2]engine.ExportSettings
	done     chan struct{}
	errs     [2]error
}

type exportThumbnail struct {
	serial uint64
	cover  edit.Cover
	burn   bool
	done   chan struct{}
	image  *image.RGBA
	err    error
}

func (v *View) thumbnail(c *ui.Context, p edit.Project, o exportOptions) {
	e := v.Editor
	cover := p.Cover
	if o.Format != exportMP4 || cover.Kind == "" {
		cover = edit.Cover{Kind: edit.CoverFrame, Frame: e.Head}
	}
	burn := o.BurnCaptions
	var img *image.RGBA
	var message string
	job := v.exportThumbnail
	pending := false
	if job != nil {
		select {
		case <-job.done:
			if job.serial == e.serial && job.cover == cover && job.burn == burn {
				img = job.image
				if job.err != nil {
					message = "无法预览画面"
				}
			} else {
				job = nil
			}
		default:
			pending = true
		}
	}
	if job == nil && p.Length() > 0 {
		p.Cover = cover
		job = &exportThumbnail{serial: e.serial, cover: cover, burn: burn, done: make(chan struct{})}
		v.exportThumbnail = job
		pending = true
		wake := e.events.export.Notify
		go func() {
			job.image, job.err = coverPicture(p, 112, burn)
			close(job.done)
			wake()
		}()
	}
	box := ui.Div(c, layout.H(112), layout.Center()).Bg(stageColor).Radius(8).Clip()
	if pending {
		message = "正在生成预览…"
	}
	if message != "" {
		box.Body(func() { ui.Text(c, tr(message)).Size(11).Color(muted) })
	}
	if img != nil {
		box.Paint(func(l *paint.List, r geom.Rect) {
			l.DrawImage(img, fitRect(r, float32(img.Rect.Dx())/float32(img.Rect.Dy())), geom.Radii{})
		})
	}
}

func (v *View) currentExportOptions() exportOptions {
	if v.exportOptions.Format == "" {
		return defaultExportOptions()
	}
	return v.exportOptions
}

func (v *View) probeVideoCodecs(settings [2]engine.ExportSettings) *encoderProbe {
	if probe := v.exportEncoderProbe; probe != nil {
		select {
		case <-probe.done:
			if probe.settings == settings {
				return probe
			}
		default:
			return nil
		}
	}
	probe := &encoderProbe{settings: settings, done: make(chan struct{})}
	v.exportEncoderProbe = probe
	wake := v.Editor.events.export.Notify
	go func() {
		for i, s := range probe.settings {
			_, probe.errs[i] = engine.ProbeVideoEncoder(s)
		}
		close(probe.done)
		wake()
	}()
	return nil
}

func (v *View) exportSelect(c *ui.Context, label string, value string, opts []ui.Option, commit func(string)) {
	ui.Row(c, func() {
		ui.Text(c, tr(label)).Size(12).Color(secondary)
		ui.Spacer(c)
		draft := ui.NewSignal(value)
		if selectControl(c, draft, opts).Width(166).Size(ui.Small).A11yLabel(exportFieldLabel(label)).Changed() {
			commit(draft.Peek())
			v.formChanged()
		}
	}, layout.Middle(), layout.Gap(8))
}

func (v *View) exportIntSelect(c *ui.Context, label string, current *int, opts []ui.Option) {
	value := strconv.Itoa(*current)
	v.exportSelect(c, label, value, opts, func(value string) {
		if parsed, err := strconv.Atoi(value); err == nil {
			*current = parsed
		}
	})
}

func (v *View) exportSettings(c *ui.Context) {
	v.Editor.events.head.Get(c)
	p := v.Editor.Project()
	v.exportOptions = v.currentExportOptions()
	o := &v.exportOptions
	canExport := true
	ui.Modal(c, field(&v.exportOpen), tr("导出")).Width(670).Centered().Footer(func() {
		ui.Row(c, func() {
			size := o.estimatedBytes(p.Ratio, p.Length(), p.Captions)
			ui.Text(c, tr("预计大小 ")+exportSizeLabel(size)).Size(12).Color(secondary)
			ui.Spacer(c)
			v.button(c, tr("取消"), lucide.X, false, func() { field(&v.exportOpen).Set(false) })
			v.primary(c, tr("选择保存位置"), lucide.FolderOpen, !canExport || v.picking, func() {
				field(&v.exportOpen).Set(false)
				v.Choose(ExportVideo)
			})
		}, layout.Middle(), layout.Gap(8))
	}).Body(func() {
		ui.Row(c, func() {
			ui.Column(c, func() {
				v.thumbnail(c, p, *o)
				keyValue(c, tr("时长"), timecode(p.Length()))
				if o.Format == exportMP4 {
					v.coverSettings(c, p)
				}
			}, layout.W(197), layout.Gap(9))
			ui.Column(c, func() {
				ui.Row(c, func() {
					ui.Text(c, tr("作品名称")).Size(12).Color(secondary)
					ui.Input(c, field(&v.exportName)).Size(ui.Small).Layout(layout.Grow(1), layout.MinW(0)).A11yLabel(tr("作品名称")).Changed()
				}, layout.Middle(), layout.Gap(10))
				v.platformExportPreset(c)
				format := string(o.Format)
				v.exportSelect(c, tr("格式"), format, []ui.Option{
					{Label: "视频 · MP4", Value: "mp4"}, {Label: "视频 · MOV", Value: "mov"},
					{Label: "仅音频 · AAC (M4A)", Value: "m4a"}, {Label: "仅音频 · WAV", Value: "wav"},
					{Label: "仅字幕 · SRT", Value: "srt", Disabled: len(p.Captions) == 0},
				}, func(value string) { o.Format = exportFormat(value) })
				canExport = o.Format != exportSRT || len(p.Captions) != 0
				if o.video() {
					canExport = v.videoExportSettings(c, p)
				}
			}, layout.Grow(1), layout.MinW(0), layout.Gap(8))
		}, layout.Gap(20))
	})
}

func (v *View) platformExportPreset(c *ui.Context) {
	presets := []struct {
		option              ui.Option
		short, fps, quality int
	}{
		{ui.Option{Label: "抖音 · 1080p30", Value: "douyin"}, 1080, 30, 0},
		{ui.Option{Label: "B 站 · 1080p60", Value: "bilibili"}, 1080, 60, 1},
		{ui.Option{Label: "YouTube · 4K30", Value: "youtube"}, 2160, 30, 1},
	}
	o := &v.exportOptions
	current := "custom"
	options := []ui.Option{{Label: "自定义", Value: current}}
	for _, p := range presets {
		options = append(options, p.option)
		if !v.exportCustomBitrate && o.Format == exportMP4 && o.Short == p.short && o.FPS == p.fps && o.Quality == p.quality {
			current = p.option.Value
		}
	}
	selected := current
	v.exportSelect(c, tr("预设"), selected, options, func(selected string) {
		if selected == current {
			return
		}
		for _, p := range presets {
			if selected == p.option.Value {
				o.Format, o.Short, o.FPS, o.Quality = exportMP4, p.short, p.fps, p.quality
				o.Kbps, o.HEVC, v.exportCustomBitrate = 0, false, false
				return
			}
		}
	})
}

func (v *View) coverSettings(c *ui.Context, p edit.Project) {
	e := v.Editor
	ui.Column(c, func() {
		switch p.Cover.Kind {
		case edit.CoverFrame:
			keyValue(c, tr("封面帧"), timecode(p.Cover.Frame))
			v.button(c, tr("定位到封面帧"), lucide.Locate, false, func() { e.Seek(p.Cover.Frame) })
		case edit.CoverImage:
			keyValue(c, tr("封面"), "本地图片")
		}
		v.button(c, tr("用当前帧作封面"), lucide.Frame, p.Length() == 0, func() {
			e.setCover(edit.Cover{Kind: edit.CoverFrame, Frame: e.Head})
		})
		v.button(c, tr("导入封面图片"), lucide.Image, v.picking, func() { v.Choose(ImportCoverImage) })
		if p.Cover.Kind != "" {
			v.button(c, tr("移除封面"), lucide.X, false, func() { e.setCover(edit.Cover{}) })
		}
	}, layout.Gap(4))
}

func (v *View) videoExportSettings(c *ui.Context, p edit.Project) bool {
	o := &v.exportOptions
	v.exportIntSelect(c, tr("分辨率"), &o.Short, []ui.Option{
		{Label: "跟随草稿", Value: "0"}, {Label: "480p", Value: "480"}, {Label: "720p", Value: "720"},
		{Label: "1080p", Value: "1080"}, {Label: "2K", Value: "1440"}, {Label: "4K", Value: "2160"},
	})
	frameRates := make([]ui.Option, 0, len(exportFrameRates))
	for _, fps := range exportFrameRates {
		value := strconv.Itoa(fps)
		frameRates = append(frameRates, ui.Option{Label: value + " fps", Value: value})
	}
	v.exportIntSelect(c, tr("帧率"), &o.FPS, frameRates)
	quality := strconv.Itoa(o.Quality)
	if v.exportCustomBitrate {
		quality = "custom"
	}
	v.exportSelect(c, tr("码率"), quality, []ui.Option{
		{Label: "低", Value: "-1"}, {Label: "推荐", Value: "0"}, {Label: "高", Value: "1"}, {Label: "自定义", Value: "custom"},
	}, func(quality string) {
		v.exportCustomBitrate = quality == "custom"
		if !v.exportCustomBitrate {
			o.Quality, _ = strconv.Atoi(quality)
			o.Kbps = 0
		}
	})
	if v.exportCustomBitrate {
		if o.Kbps == 0 {
			settings, _ := o.settings(p.Ratio)
			o.Kbps = int(settings.Bitrate / 1000)
		}
		v.number(c, tr("视频码率 (kbps)"), &o.Kbps, minExportKbps, maxExportKbps)
	} else {
		o.Quality, _ = strconv.Atoi(quality)
		o.Kbps = 0
	}
	canExport := v.videoCodecSelect(c, p.Ratio)
	w, h := exportDimensions(p.Ratio, o.shortSide())
	keyValue(c, tr("画面尺寸"), fmt.Sprintf("%d×%d", w, h))
	if len(p.Captions) != 0 {
		if checked := ui.NewSignal(o.BurnCaptions); ui.Checkbox(c, tr("将字幕烧录到画面"), checked).Changed() {
			o.BurnCaptions = checked.Peek()
			v.formChanged()
		}
	}
	return canExport
}

func (v *View) videoCodecSelect(c *ui.Context, ratio edit.Ratio) bool {
	o := v.exportOptions
	var settings [2]engine.ExportSettings
	for i := range settings {
		o.HEVC = i == 1
		s, err := o.settings(ratio)
		if err != nil {
			keyValue(c, tr("编码"), err.Error())
			return false
		}
		settings[i] = s
	}
	probe := v.probeVideoCodecs(settings)
	if probe == nil {
		keyValue(c, tr("编码"), tr("正在检测…"))
		return false
	}
	var available []ui.Option
	for i, opt := range []ui.Option{{Label: "H.264", Value: "h264"}, {Label: "HEVC (H.265)", Value: "hevc"}} {
		if probe.errs[i] == nil {
			available = append(available, opt)
		}
	}
	if len(available) == 0 {
		ui.Paragraph(c, tr("当前设置无可用编码器")).Size(12).Color(secondary)
		return false
	}
	codec := available[0].Value
	if v.exportOptions.HEVC && probe.errs[1] == nil {
		codec = "hevc"
	}
	v.exportSelect(c, tr("编码"), codec, available, func(value string) { codec = value; v.exportOptions.HEVC = value == "hevc" })
	v.exportOptions.HEVC = codec == "hevc"
	return true
}

func exportSizeLabel(size int64) string {
	if size >= 1_000_000_000 {
		return fmt.Sprintf("%.2f GB", float64(size)/1_000_000_000)
	}
	if size >= 1_000_000 {
		return fmt.Sprintf("%.1f MB", float64(size)/1_000_000)
	}
	if size >= 1000 {
		return fmt.Sprintf("%.1f KB", float64(size)/1000)
	}
	return fmt.Sprintf("%d B", size)
}

func (v *View) exportProgress(c *ui.Context) {
	e := v.Editor
	open := ui.NewSignal(true)
	ui.Modal(c, open, tr("正在导出")).Width(560).Centered().NoFooter().Keyboard(false).Closable(false).MaskClosable(false).Body(func() {
		progress := e.Progress()
		ui.Column(c, func() {
			ui.Text(c, filepath.Base(e.job.path)).Ellipsis()
			ui.Progress(c, float64(progress)).Color(accent)
			status := "正在准备素材…"
			if progress > 0 && progress < 99 {
				remaining := time.Since(e.job.started) * time.Duration(100-progress) / time.Duration(progress)
				status = tr("预计剩余 ") + remaining.Round(time.Second).String()
			} else if progress >= 99 {
				status = "正在写入文件…"
			}
			ui.Row(c, func() {
				ui.Text(c, tr(status)).Size(12).Color(secondary)
				ui.Spacer(c)
				v.button(c, tr("取消导出"), lucide.X, false, e.CancelExport)
			}, layout.Gap(8), layout.Middle())
		}, layout.Gap(14))
	})
	c.WakeAt(time.Now().Add(250 * time.Millisecond))
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

type aiKind string

const (
	aiSubtitle aiKind = "识别字幕"
	aiSilence  aiKind = "检测停顿"
	aiSpeech   aiKind = "检测口误"
	aiLyrics   aiKind = "识别歌词"
	aiMatte    aiKind = "人像抠像"
	aiImport   aiKind = "校验模型"
)

type localJob struct {
	kind      aiKind
	cancel    context.CancelFunc
	done      chan struct{}
	progress  atomic.Int32
	phase     atomic.Bool
	cancelled atomic.Bool
	project   edit.Project
	history   *edit.History
	item      int
	result    localResult
}

type localResult struct {
	err      error
	captions []edit.Caption
	pauses   []edit.Interval
	speech   []speechCandidate
	matte    string
	model    *speechModel
}

type pauseReview struct {
	project    edit.Project
	item       edit.Item
	candidates []edit.Interval
	use        []bool
}

type speechReview struct {
	pauseReview
	rows []speechCandidate
}

func (c *Controller) startLocal(kind aiKind, item int, work func(context.Context, func(float64), func()) localResult) {
	if c.aiJob != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &localJob{kind: kind, cancel: cancel, done: make(chan struct{}), history: c.history, project: c.Project(), item: item}
	c.aiJob, c.aiLast, c.aiStatus = job, kind, string(kind)
	c.events.ai.Notify()
	wake := c.wake
	go func() {
		defer func() { close(job.done); wake() }()
		job.result = work(ctx, func(f float64) { job.progress.Store(int32(max(0, min(100, int(f*100))))); c.events.aiProgress.Notify() }, func() { job.phase.Store(true); c.events.aiProgress.Notify() })
		if err := ctx.Err(); err != nil {
			job.result = localResult{err: err}
		}
	}()
}

func (c *Controller) runAI(kind aiKind, locale string) {
	p := c.Project()
	item, ok := p.Item(c.SelectedID)
	if kind == aiLyrics && (!ok || item.Kind != edit.MusicItem) {
		c.aiStatus = "请选择一个配乐片段"
		return
	}
	if !ok || kind != aiLyrics && item.Kind != "" || item.Frozen {
		c.aiStatus = "请选择一个视频片段"
		return
	}
	if p.Track(item.Track).Locked || kind == aiSubtitle && p.Track(edit.CaptionTrack).Locked ||
		kind == aiLyrics && p.Track(edit.LyricsTrack).Locked {
		c.aiStatus = edit.ErrTrackLocked.Error()
		return
	}
	asset, _ := p.Asset(item.Asset)
	if asset.Silent && kind != aiMatte {
		c.aiStatus = "此视频素材没有原声"
		return
	}
	m := c.aiModel
	fillers := defaultFillers
	if p.Fillers != nil {
		fillers = *p.Fillers
	}
	if c.aiJob != nil {
		return
	}
	if kind == aiSilence {
		c.pauseReview = nil
	}
	if kind == aiSpeech {
		c.speechReview = nil
	}
	c.startLocal(kind, item.ID, func(ctx context.Context, progress func(float64), busy func()) localResult {
		if kind == aiMatte {
			key, err := buildMatte(ctx, asset, progress)
			return localResult{matte: key, err: err}
		}
		root, err := aiCache()
		if err != nil {
			return localResult{err: err}
		}
		if err = os.MkdirAll(root, 0700); err != nil {
			return localResult{err: err}
		}
		dir, err := os.MkdirTemp(root, "job-")
		if err != nil {
			return localResult{err: err}
		}
		defer os.RemoveAll(dir)
		origin, err := audioOrigin(asset)
		if err != nil {
			return localResult{err: err}
		}
		raw, err := audioFile(ctx, asset.Path, origin, asset.Frames, dir)
		if err != nil {
			return localResult{err: err}
		}
		audioItem := item
		if item.Speed() != 100 || item.Curve != nil || item.Reversed {
			raw, err = stretchClipFile(ctx, raw, dir, item, 0, item.Duration)
			if err != nil {
				return localResult{err: err}
			}
			audioItem.In, audioItem.Phase, audioItem.Rate, audioItem.Span = 0, 0, 0, 0
			audioItem.Curve, audioItem.Reversed = nil, false
		}
		if kind == aiSilence {
			pauses, err := scanSilences(ctx, raw, audioItem, progress)
			return localResult{pauses: pauses, err: err}
		}
		wav := filepath.Join(dir, "input.wav")
		if err := pcmWAV(ctx, raw, wav, audioItem, func(f float64) { progress(f * .2) }); err != nil {
			return localResult{err: err}
		}
		if kind == aiSpeech || kind == aiLyrics {
			busy()
			rows, words, err := recognizeSpeech(ctx, wav, locale, m, kind == aiSpeech, progress)
			if err != nil {
				return localResult{err: err}
			}
			if kind == aiSpeech {
				levels, err := pcmLevels(ctx, raw, audioItem, func(float64) {})
				if err != nil {
					return localResult{err: err}
				}
				rows := speechCandidates(words, item, fillers)
				alignIsolatedFillers(rows, levels, item)
				return localResult{speech: rows}
			}
			return localResult{captions: subtitleRanges(rows, item)}
		}
		levels, err := pcmLevels(ctx, raw, audioItem, func(float64) {})
		if err != nil {
			return localResult{err: err}
		}
		busy()
		rows, err := recognize(ctx, wav, locale, m, progress)
		captions := subtitleRanges(rows, item)
		trimCaptionSilence(captions, levels, item.Start)
		return localResult{captions: captions, err: err}
	})
}

func modelPreference() string {
	root, err := aiCache()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "speech.json")
}

func savedSpeechModel() *speechModel {
	m, err := loadSpeechModel(context.Background(), modelPreference())
	if err == nil {
		return m
	}
	return defaultSpeechModel()
}

func (c *Controller) importSpeech(path string) {
	c.startLocal(aiImport, 0, func(ctx context.Context, progress func(float64), busy func()) localResult {
		busy()
		model, err := loadSpeechModel(ctx, path)
		return localResult{model: model, err: err}
	})
}

func (c *Controller) pollAI() {
	if c.audition != nil && c.audition.Position() >= c.auditionEnd {
		c.stopAudition()
	}
	job := c.aiJob
	if job == nil {
		return
	}
	select {
	case <-job.done:
	default:
		return
	}
	c.aiJob = nil
	job.cancel()
	r := job.result
	switch {
	case job.cancelled.Load() || errors.Is(r.err, context.Canceled):
		c.aiStatus = "任务已取消"
	case r.err != nil:
		c.aiStatus = r.err.Error()
	case job.kind == aiImport:
		name := modelPreference()
		data, err := json.MarshalIndent(r.model, "", "  ")
		if err == nil {
			err = os.MkdirAll(filepath.Dir(name), 0700)
		}
		if err == nil {
			err = atomicAIWrite(name, data, false)
		}
		if err != nil {
			c.aiStatus = err.Error()
			return
		}
		c.aiModel = r.model
		c.aiStatus = "本地 Whisper 清单已校验"
	case job.history != c.history || !reflect.DeepEqual(c.Project(), job.project):
		c.aiStatus = "草稿已变化，请重试"
	case job.kind == aiSubtitle:
		if len(r.captions) == 0 {
			c.aiStatus = "没有识别到字幕"
			return
		}
		item, _ := job.project.Item(job.item)
		captions := slices.DeleteFunc(job.project.Captions, func(line edit.Caption) bool { return line.Start < item.End() && line.End > item.Start })
		c.replaceCaptions(append(captions, r.captions...))
		c.aiStatus = fmt.Sprintf(tr("已添加 %d 条字幕"), len(r.captions))
	case job.kind == aiLyrics:
		if len(r.captions) == 0 {
			c.aiStatus = "没有识别到歌词"
			return
		}
		item, _ := job.project.Item(job.item)
		lyrics := slices.DeleteFunc(c.Project().Lyrics, func(line edit.Caption) bool { return line.Start < item.End() && line.End > item.Start })
		if c.history.ReplaceLyrics(append(lyrics, r.captions...)) {
			c.edited()
		}
		c.aiStatus = fmt.Sprintf(tr("歌词轨有 %d 条识别结果"), len(r.captions))
	case job.kind == aiSpeech:
		item, _ := job.project.Item(job.item)
		rows := slices.DeleteFunc(r.speech, func(row speechCandidate) bool { return intersectsTransition(job.project, row.Interval) })
		ranges := make([]edit.Interval, len(rows))
		for i, row := range rows {
			ranges[i] = row.Interval
		}
		c.speechReview = &speechReview{pauseReview{job.project, item, ranges, make([]bool, len(rows))}, rows}
		c.aiStatus = fmt.Sprintf(tr("%d 个口误候选"), len(rows))
	case job.kind == aiSilence:
		item, _ := job.project.Item(job.item)
		safe := slices.DeleteFunc(r.pauses, func(r edit.Interval) bool { return intersectsTransition(job.project, r) })
		c.pauseReview = &pauseReview{job.project, item, safe, make([]bool, len(safe))}
		c.aiStatus = fmt.Sprintf(tr("%d 个停顿候选"), len(safe))
	case job.kind == aiMatte:
		if c.history.SetMatte(job.item, edit.Matte{Key: r.matte, Strength: 100, Feather: 45}) {
			c.edited()
		}
		c.aiStatus = "人像遮罩已生成"
	}
}

func intersectsTransition(p edit.Project, r edit.Interval) bool {
	for _, edge := range p.Transitions {
		in, _ := p.Item(edge.Right)
		if r.Start < in.Start+edge.Frames && r.End > in.Start {
			return true
		}
	}
	return false
}

func (c *Controller) stopAI() {
	if job := c.aiJob; job != nil {
		job.cancelled.Store(true)
		job.cancel()
	}
}

func (c *Controller) replaceCaptions(lines []edit.Caption) {
	if c.history != nil && c.history.ReplaceCaptions(lines) {
		c.edited()
	}
}

func (c *Controller) applyPauses() {
	if c.applyReview(c.pauseReview, "停顿") {
		c.pauseReview = nil
	}
}

func (c *Controller) applySpeech() {
	if c.speechReview != nil && c.applyReview(&c.speechReview.pauseReview, "口误") {
		c.speechReview = nil
	}
}

func (c *Controller) applyReview(r *pauseReview, label string) bool {
	if r == nil {
		return false
	}
	if !reflect.DeepEqual(r.project, c.Project()) {
		c.aiStatus = "时间线已改动，请重新检测"
		return true
	}
	var picked []edit.Interval
	for i, span := range r.candidates {
		if r.use[i] {
			picked = append(picked, span)
		}
	}
	count := len(picked)
	if count == 0 {
		return false
	}
	slices.SortFunc(picked, func(a, b edit.Interval) int { return a.Start - b.Start })
	ranges := picked[:1]
	for _, span := range picked[1:] {
		last := &ranges[len(ranges)-1]
		if last.End >= span.Start {
			last.End = max(last.End, span.End)
		} else {
			ranges = append(ranges, span)
		}
	}
	if c.history.RemoveRanges(ranges) {
		c.stopAudition()
		c.edited()
		c.aiStatus = fmt.Sprintf(tr("已剪除 %d 处%s，可一次撤销"), count, tr(label))
		return true
	} else if c.Project().HasLockedTracks() {
		c.aiStatus = tr("无法剪除") + tr(label) + tr("，请检查相关轨道是否锁定")
	} else {
		c.aiStatus = "无法剪除所选范围"
	}
	return false
}

func (c *Controller) playCandidate(i int) {
	c.playReviewCandidate(c.pauseReview, i)
}

func (c *Controller) playReviewCandidate(r *pauseReview, i int) {
	if r == nil || i < 0 || i >= len(r.candidates) || !reflect.DeepEqual(r.project, c.Project()) {
		return
	}
	path := c.audio[r.item.Asset]
	if path == "" {
		c.aiStatus = "音轨仍在准备"
		return
	}
	c.Pause()
	start := max(r.item.Start, r.candidates[i].Start-5)
	end := min(r.item.End(), r.candidates[i].End+5)
	length := int64(end-start) * frameSamples
	offset := start - r.item.Start
	source := int64(r.item.SourceStart())*frameSamples/100 + int64(offset)*frameSamples
	if r.item.Speed() != 100 || r.item.Curve != nil || r.item.Reversed {
		var err error
		path, err = stretchClipFile(context.Background(), path, "", r.item, offset, end-start)
		if err != nil {
			c.aiStatus = err.Error()
			return
		}
		c.auditionTemp, source = path, 0
	}
	p, err := c.startAudio(path, []int64{source, length})
	if err != nil {
		c.stopAudition()
		c.aiStatus = err.Error()
		return
	}
	c.audition, c.auditionEnd = p, length
}

func (c *Controller) stopAudition() {
	if c.audition != nil {
		c.audition.Close()
		c.audition = nil
	}
	if c.auditionTemp != "" {
		_ = os.Remove(c.auditionTemp)
		c.auditionTemp = ""
	}
}

func (c *Controller) setMatte(id int, m edit.Matte) {
	if c.history != nil && c.history.SetMatte(id, m) {
		c.edited()
	}
}

func (c *Controller) exportCaptions(path string) error {
	if !strings.EqualFold(filepath.Ext(path), ".srt") {
		return apptext.Error("请选择 .srt 路径")
	}
	lines := c.Project().Captions
	if len(lines) == 0 {
		return apptext.Error("没有可导出的字幕")
	}
	return atomicAIWrite(path, srt(lines), true)
}

func atomicAIWrite(path string, data []byte, exclusive bool) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".subtitle-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if exclusive {
		return os.Link(temp.Name(), path)
	}
	return os.Rename(temp.Name(), path)
}

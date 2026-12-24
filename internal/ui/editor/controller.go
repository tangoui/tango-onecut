//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

type request struct {
	project     edit.Project
	frame       int
	serial      uint64
	epoch       uint64
	short       int
	surface     bool
	playing     bool
	proxyFirst  bool
	windowVideo *engine.WindowPreview
	pickID      int
	trace       *playbackTrace
}

type update struct {
	frame       picture
	serial      uint64
	audio       string
	proxy       bool
	err         error
	asset       int
	visual      *Visual
	renderTime  time.Duration
	surface     *engine.PreviewSurface
	reverse     *reverseResult
	pickImage   *image.RGBA
	provisional bool
}

type session struct {
	in       chan request
	out      chan update
	prefetch chan prefetchedPreview
	cancel   context.CancelFunc
	done     chan struct{}
	reverse  chan *reverseJob
}

type prefetchedPreview struct {
	epoch uint64
	frame int
	update
}

type exportJob struct {
	cancel   context.CancelFunc
	finished chan struct{}
	progress atomic.Uint32
	err      error
	path     string
	started  time.Time
}

type playbackClock interface {
	Position() int64
	Close()
}

type pendingMix struct {
	cancel context.CancelFunc
	done   chan struct{}
	result chan mixResult
}

type mixResult struct {
	path         string
	err          error
	head, frames int
}

type Controller struct {
	clipClipboard     edit.ClipClipboard
	propertyClipboard edit.Item
	history           *edit.History
	path              string
	Source            string
	Length            int
	Head              int
	Selected          int
	SelectedID        int
	Picture           *image.RGBA
	PicturePTS        int64
	PictureSeq        uint64
	pictureGen        uint64
	PictureWork       time.Duration
	PictureSurface    *engine.PreviewSurface
	SurfacePreview    bool
	windowPreview     *engine.WindowPreview
	previewPath       atomic.Pointer[string]
	shownPreviewPath  string
	Status            string
	ProxyReady        bool
	PreviewShort      int
	Visuals           map[int]*Visual
	audio             map[int]string
	proxies           map[int]bool
	stamps            []sourceStamp
	retiring          <-chan struct{}
	play              playbackClock
	mixing            *pendingMix
	mixedFile         string
	startAudio        func(string, []int64) (playbackClock, error)
	playStart         int
	trace             *playbackTrace
	traceFile         *playbackTraceFile
	traceDrawnSeq     uint64
	traceDrawnFrame   int
	traceDrawnAt      time.Time
	traceDrawnBackend string
	session           *session
	serial            uint64
	previewEpoch      uint64
	prefetched        []prefetchedPreview
	job               *exportJob
	reversing         *reverseJob
	pickID            int
	pickImage         *image.RGBA
	exportObserve     func(int, *image.RGBA)
	propertyPreview   struct{ before, after edit.Item }
	aiJob             *localJob
	audioTool         *audioToolJob
	voiceover         *voiceoverJob
	aiModel           *speechModel
	aiLast            aiKind
	aiStatus          string
	pauseReview       *pauseReview
	speechReview      *speechReview
	audition          playbackClock
	auditionEnd       int64
	auditionTemp      string
	events            publications
}

func NewController() *Controller {
	return &Controller{
		Selected:     -1,
		events:       newPublications(),
		PreviewShort: 360,
		aiModel:      savedSpeechModel(),
		startAudio: func(path string, ranges []int64) (playbackClock, error) {
			return engine.StartPlayback(path, ranges)
		},
	}
}

func (c *Controller) wake() { c.events.inbox.Notify() }

// EnableWindowPreview uses the window-owned compositor when available.
func (c *Controller) EnableWindowPreview() {
	c.windowPreview = engine.NewWindowPreview(func(path string) {
		old := c.previewPath.Load()
		if old == nil || *old != path {
			c.previewPath.Store(&path)
			c.wake()
		}
	})
}

func (c *Controller) Project() edit.Project {
	if c.history == nil {
		return edit.Project{}
	}
	return c.history.Project()
}

func (c *Controller) DraftPath() string { return c.path }
func (c *Controller) Playing() bool     { return c.play != nil || c.mixing != nil }
func (c *Controller) ReadyToPlay() bool {
	if c.Length == 0 || c.voiceover != nil {
		return false
	}
	for id := range usedAudio(c.Project()) {
		if c.audio[id] == "" {
			return false
		}
	}
	return true
}
func (c *Controller) CanUndo() bool   { return c.history != nil && c.history.CanUndo() }
func (c *Controller) CanRedo() bool   { return c.history != nil && c.history.CanRedo() }
func (c *Controller) Exporting() bool { return c.job != nil }
func (c *Controller) Progress() int {
	if c.job == nil {
		return 0
	}
	return int(c.job.progress.Load())
}

func (c *Controller) SetError(err error) {
	if err != nil {
		c.events.status.Notify()
		c.Status = err.Error()
	}
}

func (c *Controller) NewDraft(path string) error {
	p := edit.New(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err := edit.Create(path, p); err != nil {
		return apptext.Errorf("新建草稿: %w", err)
	}
	c.open(path, p)
	return nil
}

func (c *Controller) OpenDraft(path string) error {
	p, recovered, err := edit.Load(path)
	if err != nil {
		return err
	}
	c.open(path, p)
	if p.Source != "" {
		if err := p.CheckSource(); err != nil {
			return err
		}
	}
	if recovered {
		c.Status = "已从上一版草稿恢复"
	}
	return nil
}

func (c *Controller) open(path string, p edit.Project) {
	defer c.events.route.Notify()
	c.propertyPreview.before, c.propertyPreview.after = edit.Item{}, edit.Item{}
	c.stopAI()
	c.pauseReview = nil
	c.speechReview = nil
	c.aiStatus, c.aiLast = "", ""
	c.detach()
	c.history, c.path = edit.NewHistory(p), path
	c.Head, c.Selected, c.SelectedID = 0, -1, 0
	c.Status = "已保存"
	c.refresh()
}

func (c *Controller) Import(path string) error {
	return c.ImportVideos([]string{path})
}

func (c *Controller) ImportVideos(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	if c.history == nil {
		return apptext.Error("请先新建草稿")
	}
	assets := make([]edit.Asset, 0, len(paths))
	for _, path := range paths {
		_, n, err := Probe(path)
		if err != nil {
			return err
		}
		assets = append(assets, edit.Asset{Path: path, Frames: n})
	}
	if err := c.history.ImportAssets(assets); err != nil {
		return err
	}
	c.Head = 0
	c.edited()
	return nil
}

func (c *Controller) Save() error {
	if c.history == nil {
		return apptext.Error("没有打开的草稿")
	}
	if err := edit.Save(c.path, c.Project()); err != nil {
		return err
	}
	c.Status = "已保存"
	return nil
}

func (c *Controller) saveDraftAs(path string) error {
	if c.history == nil {
		return apptext.Error("没有打开的草稿")
	}
	if _, err := os.Lstat(path + ".bak"); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := edit.Create(path, c.Project()); err != nil {
		return err
	}
	c.path, c.Status = path, "已保存"
	return nil
}

func (c *Controller) Seek(frame int) {
	defer c.events.head.Notify()
	defer c.events.inspector.Notify()
	c.Pause()
	c.refreshSources(c.Project())
	c.Head = max(0, min(frame, c.Length-1))
	c.selectAt()
	c.queuePicture(c.Project(), false, true)
}

func (c *Controller) Split() {
	if c.history != nil && c.history.SplitItem(c.SelectedID, c.Head) {
		c.edited()
	} else {
		c.reportLockedEdit()
	}
}

func (c *Controller) Delete() {
	if c.history != nil && c.history.Remove(c.SelectedID) {
		c.edited()
	} else {
		c.reportLockedEdit()
	}
}

func (c *Controller) Select(id int) {
	p := c.Project()
	if item, ok := p.Item(id); ok && p.Track(item.Track).Locked {
		id = 0
	}
	if c.SelectedID != id {
		c.events.selection.Notify()
	}
	c.SelectedID = id
	if c.pickID != 0 && c.pickID != id {
		c.pickID, c.pickImage = 0, nil
	}
	if c.propertyPreview.after.ID != 0 && c.propertyPreview.after.ID != id {
		c.clearPropertyPreview()
	}
}

func (c *Controller) SetTrack(track int, state edit.TrackState) {
	if c.history != nil && c.history.SetTrack(track, state) {
		c.edited()
	}
}

func (c *Controller) reportLockedEdit() {
	p := c.Project()
	for track := range p.Lanes {
		if _, hit := p.Hit(track, c.Head); hit && p.Track(track).Locked {
			c.SetError(edit.ErrTrackLocked)
			return
		}
	}
	if p.HasLockedTracks() && c.SelectedID != 0 {
		c.Status = "无法编辑片段，请检查轨道锁定和播放头位置"
	}
}

func (c *Controller) apply(changed bool) {
	if changed {
		c.edited()
	} else {
		c.Status = "片段位置无效或与同轨片段重叠"
		if c.Project().HasLockedTracks() {
			c.Status += "，请检查相关轨道是否锁定"
		}
	}
}

func (c *Controller) SetMagnet(on bool) {
	if c.history != nil {
		c.apply(c.history.SetMagnet(on))
	}
}

func (c *Controller) AddLane() {
	if c.history != nil {
		c.apply(c.history.AddLane())
	}
}

func (c *Controller) AddClip(asset int) {
	if c.history == nil {
		return
	}
	id, ok := c.history.Add(asset, c.Project().MainLength(), 0, 0)
	if ok {
		c.Select(id)
	}
	c.apply(ok)
}

func (c *Controller) MoveClip(id, track, at int) {
	if c.history != nil {
		c.apply(c.history.Move(id, track, at))
	}
}

func (c *Controller) TrimClip(id int, left bool, edge int) {
	if c.history != nil {
		c.apply(c.history.Trim(id, left, edge))
	}
}

func (c *Controller) CutEdge(left bool) {
	if c.history != nil && c.history.CutEdge(c.SelectedID, left, c.Head) {
		c.edited()
	} else {
		c.reportLockedEdit()
	}
}

func (c *Controller) Freeze() {
	if c.history != nil && c.history.Freeze(c.SelectedID, c.Head, 3*edit.FPS) {
		c.edited()
	}
}

func (c *Controller) Bind() {
	p := c.Project()
	item, ok := p.Item(c.SelectedID)
	if !ok || item.Track == 0 {
		return
	}
	if item.Anchor != 0 {
		c.apply(c.history.Bind(item.ID, 0))
		return
	}
	parent, ok := p.Hit(0, item.Start)
	if !ok {
		c.Status = "副轨起点需要与主轨片段重叠"
		return
	}
	c.apply(c.history.Bind(item.ID, parent.ID))
}

func (c *Controller) Relink(asset int, path string) error {
	p := c.Project()
	old, ok := p.Asset(asset)
	if !ok {
		return apptext.Error("草稿中没有此素材")
	}
	for _, item := range p.Items {
		if item.Asset == asset && p.Track(item.Track).Locked {
			return edit.ErrTrackLocked
		}
	}
	replacement := old
	if old.Sticker {
		if _, err := loadSticker(path); err != nil {
			return err
		}
		replacement.Path = path
	} else {
		assets, err := probeDropped([]string{path})
		if err != nil {
			return err
		}
		replacement = assets[0]
	}
	if !c.history.RelinkAsset(old.ID, replacement) {
		return apptext.Error("替换素材无法覆盖原有片段")
	}
	c.edited()
	return nil
}

func (c *Controller) Undo() {
	if !c.CanUndo() {
		return
	}
	before := c.Project().Captions
	if c.history.Undo() {
		c.edited()
		c.updateCaptionStatus(before)
	}
}

func (c *Controller) Redo() {
	if !c.CanRedo() {
		return
	}
	before := c.Project().Captions
	if c.history.Redo() {
		c.edited()
		c.updateCaptionStatus(before)
	}
}

func (c *Controller) updateCaptionStatus(before []edit.Caption) {
	after := c.Project().Captions
	if c.aiJob != nil || slices.Equal(before, after) {
		return
	}
	c.aiStatus = "当前草稿无字幕"
	if len(after) > 0 {
		c.aiStatus = fmt.Sprintf(tr("当前草稿有 %d 条字幕"), len(after))
	}
}

func (c *Controller) edited() {
	c.propertyPreview.before, c.propertyPreview.after = edit.Item{}, edit.Item{}
	c.Pause()
	c.refresh()
	c.SetError(c.Save())
}

func (c *Controller) refresh() {
	defer c.events.project.Notify()
	p := c.Project()
	c.Length = p.Length()
	c.Head = max(0, min(c.Head, c.Length-1))
	c.Source = p.Source
	if item, ok := p.Item(c.SelectedID); !ok || p.Track(item.Track).Locked {
		c.selectAt()
	}
	c.refreshSources(p)
	if c.Length == 0 {
		c.Picture = nil
		c.PictureSurface = nil
	}
	c.needPicture()
}

func (c *Controller) selectAt() {
	p := c.Project()
	c.Selected = p.ClipAt(c.Head)
	item, _ := p.Hit(0, c.Head)
	c.Select(item.ID)
}

func (c *Controller) refreshSources(p edit.Project) {
	stamps := sourceStamps(p.Assets)
	needSession := len(stamps) > 0 || p.Length() > 0
	if (c.session != nil) == needSession && slices.EqualFunc(stamps, c.stamps, sameSource) {
		return
	}
	// The library offers a relink button for sources that went missing.
	c.events.library.Notify()
	c.stopSession()
	c.stamps = stamps
	if needSession {
		c.audio = make(map[int]string)
		c.proxies = make(map[int]bool)
		c.Visuals = make(map[int]*Visual)
		c.session = openSession(stamps, c.retiring, c.wake)
	}
}

func (c *Controller) detach() {
	if c.voiceover != nil {
		c.stopVoiceover(true)
		<-c.voiceover.done
		c.pollVoiceover()
	}
	if c.audioTool != nil {
		c.audioTool.cancel()
		<-c.audioTool.done
		c.audioTool = nil
	}
	c.stopSession()
	c.stamps, c.Source = nil, ""
}

func (c *Controller) closeDraft() {
	defer c.events.route.Notify()
	c.stopAI()
	c.detach()
	c.history, c.path = nil, ""
	c.Head, c.Length, c.Selected, c.SelectedID = 0, 0, -1, 0
	c.propertyPreview.before, c.propertyPreview.after = edit.Item{}, edit.Item{}
}

func (c *Controller) stopSession() {
	c.Pause()
	c.cancelReverse()
	c.pickID, c.pickImage = 0, nil
	if c.session != nil {
		c.session.cancel()
		c.retiring = c.session.done
		c.session = nil
	}
	c.audio, c.proxies, c.Visuals, c.Picture, c.ProxyReady = nil, nil, nil, nil, false
	c.PictureSurface = nil
}

func (c *Controller) needPicture() {
	c.queuePicture(c.Project(), false, false)
}

func (c *Controller) queuePicture(p edit.Project, advance, proxyFirst bool) {
	if draft := c.propertyPreview; draft.after.ID != 0 && draft.after.ID == c.SelectedID {
		for i, item := range p.Items {
			if item == draft.before && !p.Track(item.Track).Locked {
				p.Items[i] = draft.after
				break
			}
		}
	}
	c.drawProject(p, advance, proxyFirst)
}

func (c *Controller) setPropertyPreview(before, after edit.Item) {
	if c.propertyPreview.before == before && c.propertyPreview.after == after {
		return
	}
	c.propertyPreview.before, c.propertyPreview.after = before, after
	c.needPicture()
}

func (c *Controller) clearPropertyPreview() {
	c.setPropertyPreview(edit.Item{}, edit.Item{})
}

func (c *Controller) drawProject(p edit.Project, advance, proxyFirst bool) {
	if !advance {
		c.previewEpoch++
		clear(c.prefetched)
		c.prefetched = c.prefetched[:0]
	}
	c.serial++
	c.pickImage = nil
	item, _, ok := p.Sample(c.Head)
	c.ProxyReady = c.proxies[item.Asset]
	_, caption := p.CaptionAt(c.Head)
	if c.Length > 0 && !ok && !caption && len(p.Scene(c.Head)) == 0 && p.Ratio != edit.Tall && p.Ratio != edit.Square && p.Ratio != edit.Classic && c.PreviewShort == 360 {
		c.Picture, c.PicturePTS, c.PictureSeq = blackPicture, -1, c.serial
		c.PictureSurface = nil
		c.pictureGen++
		c.events.frame.Notify()
		return
	}
	if c.session == nil || c.Length == 0 {
		return
	}
	op := request{
		project: p, frame: c.Head, serial: c.serial, epoch: c.previewEpoch, short: c.PreviewShort,
		surface: c.SurfacePreview, playing: c.play != nil, windowVideo: c.windowPreview, pickID: c.pickID,
		proxyFirst: proxyFirst, trace: c.trace,
	}
	select {
	case <-c.session.in:
	default:
	}
	c.session.in <- op
	if advance && op.playing && op.windowVideo != nil {
		for _, ready := range c.prefetched {
			if ready.frame == op.frame && ready.epoch == op.epoch {
				ready.serial = op.serial
				c.acceptPicture(ready.update)
				break
			}
		}
	}
}

func (c *Controller) Pause() {
	if c.Playing() {
		defer c.events.transport.Notify()
		defer c.events.inspector.Notify()
	}
	c.stopAudition()
	if p := c.mixing; p != nil {
		p.cancel()
		c.mixing = nil
		<-p.done
	}
	if c.play != nil {
		if c.trace != nil {
			c.playPosition()
			c.finishPlaybackTrace()
		}
		c.play.Close()
		c.play = nil
	}
	if c.mixedFile != "" {
		_ = os.Remove(c.mixedFile)
		c.mixedFile = ""
	}
}

func (c *Controller) PlayPause() {
	defer c.events.inbox.Notify()
	defer c.events.transport.Notify()
	defer c.events.head.Notify()
	if c.Playing() {
		c.Pause()
		return
	}
	if !c.ReadyToPlay() {
		return
	}
	if c.Head == c.Length-1 {
		c.Seek(0)
	}
	project := c.Project()
	c.refreshSources(project)
	if !c.ReadyToPlay() {
		c.needPicture()
		return
	}
	spans := playbackSpans(project, c.Head, c.audio)
	var p playbackClock
	var err error
	if len(project.Assets) == 1 && !project.Assets[0].Silent && !project.Track(0).Muted && !project.HasSecondary() && len(project.Transitions) == 0 &&
		slices.IndexFunc(project.Items, func(i edit.Item) bool {
			s := i.Appearance()
			return i.Speed() != 100 || i.Curve != nil || i.Reversed || i.Phase != 0 || i.Span != 0 || i.Keys != nil ||
				s.Gain != 100 || s.Mute || s.FadeIn != 0 || s.FadeOut != 0 || i.Denoise > 0
		}) < 0 &&
		slices.IndexFunc(spans, func(s engine.PlaybackSpan) bool { return s.Path == "" }) < 0 {
		p, err = c.startAudio(c.audio[project.Assets[0].ID], audioRanges(project, c.Head))
	} else {
		c.startMix(project)
		return
	}
	if err != nil {
		c.SetError(err)
		return
	}
	c.startPlayback(p, c.Head)
}

func (c *Controller) startMix(project edit.Project) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &pendingMix{cancel, make(chan struct{}), make(chan mixResult)}
	c.mixing = p
	paths, head, wake := maps.Clone(c.audio), c.Head, c.wake
	go func() {
		defer close(p.done)
		path, err := prepareMix(ctx, project, paths, head)
		wake()
		select {
		case p.result <- mixResult{path, err, head, project.Length() - head}:
		case <-ctx.Done():
			if path != "" {
				_ = os.Remove(path)
			}
		}
	}()
}

func (c *Controller) StartExport(path string) {
	c.StartExportSize(path, 1080)
}

func (c *Controller) StartExportSize(path string, short int) {
	c.startExport(path, short, true)
}

func (c *Controller) startExport(path string, short int, burnCaptions bool) {
	options := defaultExportOptions()
	options.Short, options.BurnCaptions = short, burnCaptions
	c.startConfiguredExport(path, options)
}

func (c *Controller) startConfiguredExport(path string, options exportOptions) {
	if c.job != nil || c.Length == 0 && options.Format != exportSRT {
		return
	}
	c.Pause()
	ctx, cancel := context.WithCancel(context.Background())
	job := &exportJob{cancel: cancel, finished: make(chan struct{}), path: path, started: time.Now()}
	c.job = job
	c.events.export.Notify()
	c.events.transport.Notify()
	p, wake, observe := c.Project(), c.wake, c.exportObserve
	go func() {
		defer cancel()
		job.err = exportWithOptions(ctx, p, path, options, func(p float64) {
			job.progress.Store(uint32(p * 100))
			c.events.export.Notify()
		}, observe)
		close(job.finished)
		wake()
	}()
}

func (c *Controller) CancelExport() {
	if c.job != nil {
		c.job.cancel()
	}
}

func (c *Controller) Poll() {
	status, job, ai, audition := c.Status, c.job, c.aiJob, c.audition != nil
	reverse, audio, voice, mix := c.reversing, c.audioTool, c.voiceover, c.mixing
	defer func() {
		if c.Status != status {
			c.events.status.Notify()
		}
		if job != c.job {
			c.events.export.Notify()
			c.events.transport.Notify()
		}
		if ai != c.aiJob || audition != (c.audition != nil) {
			c.events.ai.Notify()
		}
		if reverse != nil || audio != c.audioTool || voice != c.voiceover {
			c.events.inspector.Notify()
		}
		if voice != c.voiceover {
			c.events.library.Notify()
			c.events.transport.Notify()
		}
		if mix != c.mixing {
			c.events.transport.Notify()
		}
	}()
	c.pollAI()
	c.pollAudioTool()
	c.pollVoiceover()
	if c.play != nil && c.session != nil && c.windowPreview != nil {
		c.prefetched = slices.DeleteFunc(c.prefetched, func(p prefetchedPreview) bool {
			return p.frame <= c.Head || p.epoch != c.previewEpoch
		})
		for n := len(c.session.prefetch); n > 0; n-- {
			p := <-c.session.prefetch
			if p.epoch == c.previewEpoch && p.frame > c.Head {
				c.prefetched = append(c.prefetched, p)
			}
		}
	}
	c.pollPlayback()
	if c.session != nil {
		for n := len(c.session.out); n > 0; n-- {
			u := <-c.session.out
			if u.reverse != nil {
				c.finishReverse(u.reverse)
			}
			if u.serial == 0 || u.serial == c.serial {
				c.SetError(u.err)
			}
			if u.audio != "" {
				c.audio[u.asset] = u.audio
				c.events.inspector.Notify()
				c.events.transport.Notify()
			}
			if u.proxy {
				c.proxies[u.asset] = true
				c.events.transport.Notify()
				item, _, _ := c.Project().Sample(c.Head)
				c.ProxyReady = c.proxies[item.Asset]
			}
			if u.visual != nil {
				c.Visuals[u.asset] = u.visual
				c.events.visuals.Notify()
			}
			if u.serial != c.PictureSeq {
				c.acceptPicture(u)
			}
		}
	}
	if path := c.previewPath.Load(); path != nil && *path != c.shownPreviewPath {
		c.shownPreviewPath = *path
		c.Status = tr("预览渲染 · ") + *path
	}
	if pending := c.mixing; pending != nil {
		select {
		case r := <-pending.result:
			c.mixing = nil
			pending.cancel()
			if r.err != nil {
				c.SetError(r.err)
			} else {
				c.mixedFile = r.path
				play, err := c.startAudio(r.path, []int64{0, int64(r.frames) * frameSamples})
				if err != nil {
					c.SetError(err)
					c.Pause()
				} else {
					c.startPlayback(play, r.head)
				}
			}
		default:
		}
	}
	if job := c.job; job != nil {
		select {
		case <-job.finished:
			c.job = nil
			switch {
			case errors.Is(job.err, context.Canceled):
				c.Status = "导出已取消"
			case job.err != nil:
				c.Status = tr("导出失败 · ") + job.err.Error()
			default:
				c.Status = tr("已导出 ") + filepath.Base(job.path)
			}
		default:
		}
	}
}

func (c *Controller) acceptPicture(u update) {
	if u.serial != c.serial || u.frame.img == nil && u.surface == nil {
		return
	}
	c.Picture, c.PicturePTS = u.frame.img, u.frame.pts
	if !u.provisional {
		c.PictureSeq = u.serial
	}
	c.pictureGen++
	c.events.frame.Notify()
	c.PictureWork = u.renderTime
	c.PictureSurface = u.surface
	c.pickImage = u.pickImage
}

func (c *Controller) pollPlayback() {
	if c.play == nil {
		return
	}
	position := c.playPosition()
	if position < 0 {
		return
	}
	at := c.playStart + int(position)/frameSamples
	frame := min(c.Length-1, at)
	if frame != c.Head {
		p := c.Project()
		// Unkeyed properties only depend on whether editing is available at the playhead.
		if item, ok := p.Item(c.SelectedID); ok && item.Keys == nil {
			inside := func(at int) bool { return at >= item.Start && at < item.End() }
			if inside(c.Head) != inside(frame) {
				c.events.inspector.Notify()
			}
		}
		c.Head = frame
		c.events.head.Notify()
		c.queuePicture(p, true, false)
	}
	if at >= c.Length {
		c.Pause()
	}
}

func (c *Controller) Style(id int, s edit.Style, label string) {
	if c.history != nil && c.history.Style(id, s, label) {
		c.edited()
	}
}

func (c *Controller) SetAppearance(item edit.Item, style edit.Style, label string, look edit.Look, speed int) {
	c.setTypography(item, style, label, look, speed, item.Type)
}

func (c *Controller) setTypography(item edit.Item, style edit.Style, label string, look edit.Look, speed int, typography edit.TextStyle) {
	if c.history != nil && c.history.SetTypography(item.ID, style, label, look, speed, typography) {
		c.edited()
	} else {
		c.needPicture()
		if speed != item.Speed() || look != item.Look || typography != item.Type || label != item.Text || style != item.Appearance() {
			c.SetError(apptext.Error("不能应用此设置，请检查裁剪范围、片段重叠或轨道锁定"))
		}
	}
}

func (c *Controller) Ratio(r edit.Ratio) {
	if c.history != nil && c.history.SetRatio(r) {
		c.edited()
	}
}

func (c *Controller) Dissolve(id, n int) {
	c.SetTransition(id, n, "")
}

func (c *Controller) SetTransition(id, n int, kind string) {
	if c.history != nil && c.history.SetTransition(id, n, kind) {
		c.edited()
	}
}

func (c *Controller) AddEffect(kind string) {
	if c.history == nil {
		return
	}
	id, ok := c.history.AddEffect(kind, c.Head)
	if ok {
		c.Select(id)
		c.edited()
	} else {
		c.SetError(apptext.Error("当前播放头位置没有可用的特效轨"))
	}
}

func (c *Controller) AddOverlay(kind edit.ItemKind, label string) {
	c.addStyledOverlay(kind, label, edit.TextStyle{})
}

func (c *Controller) addStyledOverlay(kind edit.ItemKind, label string, typography edit.TextStyle) {
	if c.history == nil {
		return
	}
	id, ok := c.history.AddStyledOverlay(kind, label, typography, c.Head)
	if ok {
		c.Select(id)
	}
	c.apply(ok)
}

func (c *Controller) AddSticker(path string) error {
	if c.history == nil {
		return apptext.Error("请先新建草稿")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := loadSticker(abs); err != nil {
		return err
	}
	id, ok := c.history.AddSticker(abs, c.Head)
	if !ok {
		return apptext.Error("当前位置没有可用的贴纸轨或素材数量已达上限")
	}
	c.Select(id)
	c.edited()
	return nil
}

func (c *Controller) AddMusic(path string) error {
	a, err := probeMusic(path)
	if err != nil {
		return err
	}
	if c.history == nil {
		return apptext.Error("请先新建草稿")
	}
	id, ok := c.history.AddMusic(a, c.Head)
	if !ok {
		return apptext.Error("当前位置没有足够的副轨空间")
	}
	c.Select(id)
	c.edited()
	return nil
}

func (c *Controller) toggleBeat() {
	if c.history != nil && c.history.ToggleBeat(c.Head) {
		c.edited()
	}
}

func (c *Controller) Quality(short int) {
	defer c.events.transport.Notify()
	c.PreviewShort = short
	c.needPicture()
}

func (c *Controller) Close() {
	if job := c.aiJob; job != nil {
		job.cancel()
		<-job.done
		c.aiJob = nil
	}
	c.detach()
	if c.retiring != nil {
		<-c.retiring
	}
	if job := c.job; job != nil {
		job.cancel()
		<-job.finished
	}
	if c.traceFile != nil {
		c.traceFile.writes.Wait()
	}
}

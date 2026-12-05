//go:build darwin && cgo

package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"yijian/internal/edit"
	"yijian/spike/engine"
)

type request struct {
	project edit.Project
	frame   int
	serial  uint64
}

type update struct {
	frame  picture
	serial uint64
	audio  string
	proxy  bool
	err    error
}

type session struct {
	in     chan request
	out    chan update
	cancel context.CancelFunc
	done   chan struct{}
}

func openSession(path string, sourceFrames int, wake func()) *session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{make(chan request, 1), make(chan update, 16), cancel, make(chan struct{})}
	send := func(result update) {
		select {
		case s.out <- result:
			wake()
		case <-ctx.Done():
		}
	}
	go func() {
		defer close(s.done)
		v, err := newPreview(path)
		if err != nil {
			send(update{err: err})
			return
		}
		defer v.close()
		proxies := make(chan *proxy)
		var prep sync.WaitGroup
		info := v.source.info
		var pcmPath string
		defer func() {
			prep.Wait()
			if pcmPath != "" {
				_ = os.Remove(pcmPath)
			}
		}()
		prep.Go(func() {
			path, err := audioFile(ctx, path, info.StartUS, sourceFrames, "")
			pcmPath = path
			send(update{audio: path, err: err})
		})
		prep.Go(func() {
			p, err := makeProxy(ctx, path, "")
			if err != nil {
				return
			}
			select {
			case proxies <- p:
			case <-ctx.Done():
				p.close()
			}
		})
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-proxies:
				v.proxy = p
				send(update{proxy: true})
			case op := <-s.in:
				pic, err := v.frame(op.project, op.frame)
				send(update{frame: pic, serial: op.serial, err: err})
				if v.proxy != nil {
					for _, offset := range []int{1, -1, 2} {
						if len(s.in) > 0 || ctx.Err() != nil {
							break
						}
						_, _ = v.frame(op.project, op.frame+offset)
					}
				}
			}
		}
	}()
	return s
}

type exportJob struct {
	cancel   context.CancelFunc
	finished chan struct{}
	progress atomic.Uint32
	err      error
	path     string
}

type playbackClock interface {
	Position() int64
	Close()
}

type Controller struct {
	history    *edit.History
	path       string
	Source     string
	Length     int
	Head       int
	Selected   int
	Picture    *image.RGBA
	PicturePTS int64
	PictureSeq uint64
	Status     string
	ProxyReady bool
	audio      string
	play       playbackClock
	startAudio func(string, []int64) (playbackClock, error)
	playStart  int
	session    *session
	serial     uint64
	job        *exportJob
	wake       func()
}

func NewController() *Controller {
	return &Controller{
		Selected: -1,
		wake:     func() {},
		startAudio: func(path string, ranges []int64) (playbackClock, error) {
			return engine.StartPlayback(path, ranges)
		},
	}
}

func (c *Controller) SetWake(wake func()) { c.wake = wake }

func (c *Controller) Project() edit.Project {
	if c.history == nil {
		return edit.Project{}
	}
	return c.history.Project()
}

func (c *Controller) DraftPath() string { return c.path }
func (c *Controller) Playing() bool     { return c.play != nil }
func (c *Controller) ReadyToPlay() bool { return c.audio != "" && c.Length > 0 }
func (c *Controller) CanUndo() bool     { return c.history != nil && c.history.CanUndo() }
func (c *Controller) CanRedo() bool     { return c.history != nil && c.history.CanRedo() }
func (c *Controller) Exporting() bool   { return c.job != nil }
func (c *Controller) Progress() int {
	if c.job == nil {
		return 0
	}
	return int(c.job.progress.Load())
}

func (c *Controller) SetError(err error) {
	if err != nil {
		c.Status = err.Error()
	}
}

func (c *Controller) NewDraft(path string) error {
	p := edit.New(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err := edit.Create(path, p); err != nil {
		return fmt.Errorf("新建草稿: %w", err)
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
	c.detach()
	c.history, c.path = edit.NewHistory(p), path
	c.Head, c.Selected = 0, -1
	c.Status = "已保存"
	c.refresh()
}

func (c *Controller) Import(path string) error {
	if c.history == nil {
		return errors.New("请先新建草稿")
	}
	_, n, err := Probe(path)
	if err != nil {
		return err
	}
	if err := c.history.Import(path, n); err != nil {
		return err
	}
	c.Head = 0
	c.edited()
	return nil
}

func (c *Controller) Save() error {
	if c.history == nil {
		return errors.New("没有打开的草稿")
	}
	if err := edit.Save(c.path, c.Project()); err != nil {
		return err
	}
	c.Status = "已保存"
	return nil
}

func (c *Controller) Seek(frame int) {
	c.Pause()
	c.Head = max(0, min(frame, c.Length-1))
	c.Selected = c.Project().ClipAt(c.Head)
	c.needPicture()
}

func (c *Controller) Split() {
	if c.history != nil && c.history.Split(c.Head) {
		c.edited()
	}
}

func (c *Controller) Delete() {
	if c.history != nil && c.history.Delete(c.Selected) {
		c.edited()
	}
}

func (c *Controller) Undo() {
	if c.CanUndo() && c.history.Undo() {
		c.edited()
	}
}

func (c *Controller) Redo() {
	if c.CanRedo() && c.history.Redo() {
		c.edited()
	}
}

func (c *Controller) edited() {
	c.Pause()
	c.refresh()
	c.SetError(c.Save())
}

func (c *Controller) refresh() {
	p := c.Project()
	c.Length = p.Length()
	c.Head = max(0, min(c.Head, c.Length-1))
	c.Selected = p.ClipAt(c.Head)
	if c.Source != p.Source {
		c.detach()
		c.Source = p.Source
		if p.Source != "" && p.CheckSource() == nil {
			c.session = openSession(p.Source, p.SourceFrames, c.wake)
		}
	}
	if c.Length == 0 {
		c.Picture = nil
	}
	c.needPicture()
}

func (c *Controller) detach() {
	c.Pause()
	if c.session != nil {
		c.session.cancel()
		c.session = nil
	}
	c.Source, c.audio, c.Picture, c.ProxyReady = "", "", nil, false
}

func (c *Controller) needPicture() {
	c.serial++
	if c.session == nil || c.Length == 0 {
		return
	}
	op := request{c.Project(), c.Head, c.serial}
	select {
	case <-c.session.in:
	default:
	}
	c.session.in <- op
}

func (c *Controller) Pause() {
	if c.play != nil {
		c.play.Close()
		c.play = nil
	}
}

func (c *Controller) PlayPause() {
	if c.play != nil {
		c.Pause()
		return
	}
	if !c.ReadyToPlay() {
		return
	}
	if c.Head == c.Length-1 {
		c.Seek(0)
	}
	p, err := c.startAudio(c.audio, audioRanges(c.Project(), c.Head))
	if err != nil {
		c.SetError(err)
		return
	}
	c.play, c.playStart = p, c.Head
}

func (c *Controller) StartExport(path string) {
	if c.job != nil || c.Length == 0 {
		return
	}
	c.Pause()
	ctx, cancel := context.WithCancel(context.Background())
	job := &exportJob{cancel: cancel, finished: make(chan struct{}), path: path}
	c.job = job
	p, wake := c.Project(), c.wake
	go func() {
		job.err = Export(ctx, p, path, func(p float64) {
			job.progress.Store(uint32(p * 100))
		})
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
	if c.session != nil {
		for n := len(c.session.out); n > 0; n-- {
			u := <-c.session.out
			if u.serial == 0 || u.serial == c.serial {
				c.SetError(u.err)
			}
			if u.audio != "" {
				c.audio = u.audio
			}
			c.ProxyReady = c.ProxyReady || u.proxy
			if u.serial == c.serial && u.frame.img != nil {
				c.Picture, c.PicturePTS, c.PictureSeq = u.frame.img, u.frame.pts, u.serial
			}
		}
	}
	if c.play != nil {
		position := c.play.Position()
		if position >= 0 {
			frame := min(c.Length-1, c.playStart+int(position)/frameSamples)
			if frame != c.Head {
				c.Head = frame
				c.Selected = c.Project().ClipAt(frame)
				c.needPicture()
			}
			if c.playStart+int(position)/frameSamples >= c.Length {
				c.Pause()
			}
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
				c.Status = "导出失败 · " + job.err.Error()
			default:
				c.Status = "已导出 " + filepath.Base(job.path)
			}
		default:
		}
	}
}

func (c *Controller) Close() {
	s := c.session
	c.detach()
	if s != nil {
		<-s.done
	}
	if job := c.job; job != nil {
		job.cancel()
		<-job.finished
	}
}

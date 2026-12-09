//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"image"
	"os"
	"slices"
	"sync"
	"time"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type sourceStamp struct {
	edit.Asset
	mod, size int64
	file      os.FileInfo
}

func sourceStamps(assets []edit.Asset) []sourceStamp {
	var out []sourceStamp
	for _, a := range assets {
		s := sourceStamp{Asset: a, size: -1}
		if info, err := os.Stat(a.Path); err == nil && info.Mode().IsRegular() {
			s.mod, s.size = info.ModTime().UnixNano(), info.Size()
			s.file = info
			// Windows initializes file identity lazily. Capture it while
			// the path still refers to the same file as this snapshot.
			_ = os.SameFile(info, info)
		}
		out = append(out, s)
	}
	return out
}

func sameSource(a, b sourceStamp) bool {
	return a.Asset == b.Asset && a.mod == b.mod && a.size == b.size &&
		((a.file == nil && b.file == nil) || os.SameFile(a.file, b.file))
}

type Visual struct {
	Thumbs []*image.RGBA
	Wave   []float32
}

func (v *Visual) thumbnail(frame, frames int) *image.RGBA {
	if v == nil || len(v.Thumbs) == 0 || frames <= 0 {
		return nil
	}
	frame = max(0, min(frames-1, frame))
	return v.Thumbs[frame*len(v.Thumbs)/frames]
}

var blackPicture = func() *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, previewWidth, previewHeight))
	for i := 3; i < len(im.Pix); i += 4 {
		im.Pix[i] = 255
	}
	return im
}()

type previewPool struct {
	readers  map[int]*Preview
	order    []int
	proxies  map[int]*proxy
	reversed map[int]*proxy
	renderer sceneRenderer
	planar   bool
}

func (p *previewPool) frame(project edit.Project, frame, short int) (picture, error) {
	return p.frameAt(project, float64(frame), 1, short)
}

func (p *previewPool) frameAt(project edit.Project, frame, step float64, short int) (picture, error) {
	w, h := exportDimensions(project.Ratio, short)
	return p.renderer.frameAt(project, frame, step, short, func(c edit.Item, n float64) (picture, error) {
		a, _ := project.Asset(c.Asset)
		return p.source(c, a, n, w, h)
	})
}

func (p *previewPool) prepare(project edit.Project, frame, short int) (preparedScene, error) {
	w, h := exportDimensions(project.Ratio, short)
	type decode struct {
		reader  *Preview
		at      int64
		planar  bool
		content bool
		pic     picture
		err     error
		done    chan struct{}
	}
	layers := project.Scene(frame)
	jobs := make([]decode, 0, len(layers))
	byID := make(map[int]int, len(layers))
	backgroundID := canvasBackgroundItem(layers)
	for _, layer := range layers {
		item := layer.Item
		if !layer.Visible() || item.Kind != "" || (item.Appearance().Opacity == 0 && item.ID != p.renderer.pickID) {
			continue
		}
		a, _ := project.Asset(item.Asset)
		r, target, planar, err := p.selectReader(item, a, layerSourcePosition(item, float64(frame), 1), w, h)
		if err != nil {
			return preparedScene{}, err
		}
		byID[item.ID] = len(jobs)
		content := item.ID != p.renderer.pickID && (item.Appearance().Radius > 0 ||
			item.ID == backgroundID && item.Background.Mode != "")
		jobs = append(jobs, decode{reader: r, at: target, planar: planar, content: content})
	}
	if len(jobs) < 2 {
		return p.renderer.prepareLayers(project, layers, float64(frame), 1, short, func(c edit.Item, _ float64) (picture, error) {
			job := &jobs[byID[c.ID]]
			return job.reader.readFitted(job.at, true, job.planar, job.content)
		})
	}
	// Each job owns its clip's reader until preparation finishes. The scene
	// can rasterize text or prepare an earlier layer while other clips decode.
	for i := range jobs {
		job := &jobs[i]
		job.done = make(chan struct{})
		go func() {
			job.pic, job.err = job.reader.readFitted(job.at, true, job.planar, job.content)
			close(job.done)
		}()
	}
	result, err := p.renderer.prepareLayers(project, layers, float64(frame), 1, short, func(c edit.Item, _ float64) (picture, error) {
		job := &jobs[byID[c.ID]]
		<-job.done
		return job.pic, job.err
	})
	for i := range jobs {
		<-jobs[i].done
	}
	return result, err
}

func (p *previewPool) source(item edit.Item, a edit.Asset, n float64, w, h int) (picture, error) {
	r, target, planar, err := p.selectReader(item, a, n, w, h)
	if err != nil {
		return picture{}, err
	}
	return r.read(target, true, planar)
}

func (p *previewPool) selectReader(item edit.Item, a edit.Asset, n float64, w, h int) (*Preview, int64, bool, error) {
	clip := item.ID
	r := p.readers[clip]
	if r != nil && (r.width != w || r.height != h) {
		r.source.reader.Close()
		delete(p.readers, clip)
		i := slices.Index(p.order, clip)
		p.order = slices.Delete(p.order, i, i+1)
		r = nil
	}
	if r == nil {
		if len(p.order) == edit.MaxLanes+1 {
			id := p.order[0]
			p.readers[id].source.reader.Close()
			delete(p.readers, id)
			p.order = p.order[1:]
		}
		var err error
		r, err = newPreviewSize(a.Path, w, h)
		if err != nil {
			return nil, 0, false, err
		}
		p.readers[clip] = r
	} else {
		i := slices.Index(p.order, clip)
		p.order = slices.Delete(p.order, i, i+1)
	}
	p.order = append(p.order, clip)
	target := max(0, min(int64(n*1_000_000/edit.FPS), r.source.info.DurationUS-1))
	if w == previewWidth && h == previewHeight {
		r.proxy = p.proxies[a.ID]
		if q := p.reversed[a.ID]; item.Reversed && q != nil && target >= q.frames[0].pts && target < q.end {
			r.proxy = q
		}
	}
	// Color grading and chroma thresholds use the same decoded RGB as export.
	planar := p.planar && p.renderer.pickID != item.ID && item.Matte.Key == "" && !item.Chroma.Enabled && !item.Grade.Active()
	return r, target, planar, nil
}

func (p *previewPool) primeTransition(op request) {
	for _, transition := range op.project.Transitions {
		item, ok := op.project.Item(transition.Right)
		if !ok || item.Start <= op.frame+2 || item.Start > op.frame+6 || p.readers[item.ID] != nil ||
			op.project.Track(item.Track).Hidden || item.Appearance().Opacity == 0 {
			continue
		}
		stop := engine.PreviewTimer("transition_prime")
		a, _ := op.project.Asset(item.Asset)
		w, h := exportDimensions(op.project.Ratio, op.short)
		reader, target, planar, err := p.selectReader(item, a, layerSourcePosition(item, float64(item.Start), 1), w, h)
		if err == nil {
			_, _ = reader.readFitted(target, true, planar, item.Appearance().Radius > 0)
		}
		stop()
		return
	}
}

type proxyReady struct {
	id    int
	proxy *proxy
}

func openSession(assets []sourceStamp, previous <-chan struct{}, wake func()) *session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{in: make(chan request, 1), out: make(chan update, 16), prefetch: make(chan prefetchedPreview, 4), cancel: cancel,
		done: make(chan struct{}), reverse: make(chan *reverseJob, 1)}
	send := func(u update) {
		select {
		case s.out <- u:
			wake()
		case <-ctx.Done():
		}
	}
	go func() {
		defer close(s.done)
		if previous != nil {
			<-previous
		}
		if ctx.Err() != nil {
			return
		}
		pool := previewPool{readers: make(map[int]*Preview), proxies: make(map[int]*proxy), reversed: make(map[int]*proxy)}
		drafts := previewPool{readers: make(map[int]*Preview), proxies: pool.proxies, reversed: pool.reversed}
		ready := make(chan proxyReady)
		reverseReady := make(chan reverseResult)
		var workers sync.WaitGroup
		defer func() {
			workers.Wait()
			for _, v := range pool.readers {
				v.source.reader.Close()
			}
			for _, v := range drafts.readers {
				v.source.reader.Close()
			}
			for _, p := range pool.proxies {
				p.close()
			}
			for _, p := range pool.reversed {
				p.close()
			}
			pool.renderer.close()
			drafts.renderer.close()
		}()
		workers.Go(func() {
			paths := make(map[int]string)
			defer removeAudio(paths)
			prepareVisuals(ctx, assets, paths, send)
			<-ctx.Done()
		})
		workers.Go(func() {
			budget := int64(maxProxy)
			for _, asset := range assets {
				if ctx.Err() != nil || budget <= 0 {
					return
				}
				if asset.size < 0 || asset.Audio || asset.Sticker {
					continue
				}
				p, err := makeProxyBudget(ctx, asset.Path, "", budget)
				if err != nil {
					continue
				}
				budget -= p.size()
				select {
				case ready <- proxyReady{asset.ID, p}:
				case <-ctx.Done():
					p.close()
					return
				}
			}
		})
		ahead := 1
		cached := make(map[int]update, 2)
		var playing request
		var nextFrame int
		makePicture := func(pool *previewPool, op request, frame int) (result update) {
			if op.trace != nil {
				defer func() {
					if result.err == nil {
						op.trace.prepare(frame, time.Now(), result.renderTime)
					}
				}()
			}
			now := time.Now()
			pool.renderer.pickID = op.pickID
			pool.planar = op.windowVideo != nil && op.windowVideo.Planar()
			pool.renderer.cpuCutouts = !engine.UsesMetalComposition && op.windowVideo == nil
			if op.windowVideo != nil {
				scene, err := pool.prepare(op.project, frame, op.short)
				engine.PreviewDuration("prepare", time.Since(now))
				u := update{err: err, pickImage: pool.renderer.pickImage}
				if err == nil {
					u.frame.pts = scene.pts
					u.surface = op.windowVideo.Surface(scene.size, scene.layers, func() *image.RGBA {
						var cpu sceneRenderer
						defer cpu.close()
						img, _ := scene.compose(&cpu)
						return img
					})
				}
				u.renderTime = time.Since(now)
				return u
			}
			pic, err := pool.frame(op.project, frame, op.short)
			u := update{frame: pic, err: err, pickImage: pool.renderer.pickImage}
			if op.surface && pic.img != nil {
				u.surface = engine.NewPreviewSurface(pic.img)
			}
			u.renderTime = time.Since(now)
			engine.PreviewDuration("prepare_total", u.renderTime)
			return u
		}
		for {
			if playing.playing && nextFrame <= playing.frame+ahead && nextFrame < playing.project.Length() &&
				len(s.in) == 0 && ctx.Err() == nil {
				u := makePicture(&pool, playing, nextFrame)
				cached[nextFrame] = u
				if playing.windowVideo != nil && u.surface != nil {
					// A future frame is consumed on the normal playback wake.
					// Waking now would repaint the current frame unnecessarily.
					select {
					case s.prefetch <- prefetchedPreview{playing.epoch, nextFrame, u}:
					default:
					}
				}
				nextFrame++
				continue
			}
			if playing.playing && playing.windowVideo != nil && playing.windowVideo.Planar() &&
				len(s.in) == 0 && ctx.Err() == nil {
				pool.primeTransition(playing)
			}
			select {
			case <-ctx.Done():
				return
			case r := <-ready:
				pool.proxies[r.id] = r.proxy
				clear(cached)
				send(update{asset: r.id, proxy: true})
			case job := <-s.reverse:
				workers.Go(func() {
					stop := context.AfterFunc(ctx, job.cancel)
					defer stop()
					f, err := makeReverseProxy(job.ctx, job.asset, job.item, func(n float64) {
						job.progress.Store(uint32(n * 100))
						wake()
					})
					select {
					case reverseReady <- reverseResult{job, f, err}:
					case <-ctx.Done():
						if f != nil {
							f.close()
						}
					}
				})
			case r := <-reverseReady:
				clear(cached)
				if r.proxy != nil && r.job.ctx.Err() == nil {
					for id, old := range pool.reversed {
						old.close()
						delete(pool.reversed, id)
					}
					pool.reversed[r.job.asset.ID] = r.proxy
				} else if r.proxy != nil {
					r.proxy.close()
				}
				r.proxy = nil
				send(update{reverse: &r})
			case op := <-s.in:
				if op.epoch != playing.epoch || !op.playing || op.short != playing.short {
					clear(cached)
				}
				if op.proxyFirst && op.short > 360 && op.pickID == 0 && proxySceneReady(op.project, op.frame, pool.proxies) {
					approx := op
					approx.short, approx.windowVideo, approx.surface = 360, nil, false
					u := makePicture(&drafts, approx, op.frame)
					if u.err == nil && len(s.in) == 0 {
						u.serial, u.provisional = op.serial, true
						send(u)
					}
					if len(s.in) != 0 {
						continue
					}
				}
				u, ok := cached[op.frame]
				if !ok || u.err != nil {
					u = makePicture(&pool, op, op.frame)
				}
				for frame := range cached {
					if frame <= op.frame {
						delete(cached, frame)
					}
				}
				playing, nextFrame = op, op.frame+1
				ahead = 1
				if op.windowVideo != nil {
					ahead = 2
				}
				for {
					if _, exists := cached[nextFrame]; !exists {
						break
					}
					nextFrame++
				}
				u.serial = op.serial
				if len(s.in) == 0 {
					send(u)
				}
			}
		}
	}()
	return s
}

func proxySceneReady(project edit.Project, frame int, proxies map[int]*proxy) bool {
	if w, h := exportDimensions(project.Ratio, 360); w != previewWidth || h != previewHeight {
		return false
	}
	found := false
	for _, layer := range project.Scene(frame) {
		if !layer.Visible() || layer.Item.Kind != "" {
			continue
		}
		if proxies[layer.Item.Asset] == nil {
			return false
		}
		found = true
	}
	return found
}

func prepareVisuals(ctx context.Context, assets []sourceStamp, paths map[int]string, send func(update)) {
	budget := int64(maxPCM)
	for _, a := range assets {
		if ctx.Err() != nil {
			return
		}
		if a.size < 0 {
			continue
		}
		visual := &Visual{}
		if a.Sticker {
			if media, err := loadSticker(a.Path); err == nil {
				visual.Thumbs = []*image.RGBA{media.at(0)}
			}
		} else if !a.Audio {
			visual.Thumbs = makeThumbs(ctx, a.Asset)
		}
		send(update{asset: a.ID, visual: visual})
		if a.Silent {
			continue
		}
		need := int64(a.Frames) * frameSamples * 4
		if need > budget {
			continue
		}
		origin, err := audioOrigin(a.Asset)
		if err == nil {
			paths[a.ID], err = audioFile(ctx, a.Path, origin, a.Frames, "")
		}
		if err != nil {
			send(update{asset: a.ID, err: err})
			continue
		}
		budget -= need
		send(update{asset: a.ID, audio: paths[a.ID], visual: &Visual{Thumbs: visual.Thumbs, Wave: wavePeaks(paths[a.ID], a.Frames)}})
	}
}

func makeThumbs(ctx context.Context, a edit.Asset) []*image.RGBA {
	const w, h, count = 96, 54, 12
	v, err := newRenderSource(a.Path, w, h)
	if err != nil {
		return nil
	}
	defer v.reader.Close()
	var images []*image.RGBA
	for i := range min(a.Frames, count) {
		if ctx.Err() != nil {
			return nil
		}
		n := a.Frames * (2*i + 1) / (2 * min(a.Frames, count))
		raw := make([]byte, w*h*4)
		if _, err := v.read(sourcePTS(n, v.info), raw); err == nil {
			images = append(images, frameImageSized(raw, w, h))
		}
	}
	return images
}

func wavePeaks(path string, frames int) []float32 {
	const bins = 512
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	peaks := make([]float32, bins)
	block := make([]byte, 4096)
	length := int64(frames) * engine.SampleRate / edit.FPS
	for i := range bins {
		start, end := int64(i)*length/bins, int64(i+1)*length/bins
		center := (start + end) / 2
		at := max(start, center-int64(len(block)/8))
		read, _ := f.ReadAt(block[:min(int64(len(block)), (end-at)*4)], at*4)
		peak := 0
		for j := 0; j+1 < read; j += 2 {
			n := int(int16(binary.LittleEndian.Uint16(block[j:])))
			peak = max(peak, n, -n)
		}
		peaks[i] = float32(peak) / 32768
	}
	return peaks
}

//go:build darwin && cgo

package editor

import (
	"context"
	"encoding/binary"
	"image"
	"os"
	"slices"
	"sync"
	"syscall"

	"yijian/internal/edit"
	"yijian/spike/engine"
)

type sourceStamp struct {
	edit.Asset
	mod, size int64
	inode     uint64
	dev       int32
}

func sourceStamps(assets []edit.Asset) []sourceStamp {
	var out []sourceStamp
	for _, a := range assets {
		s := sourceStamp{Asset: a, size: -1}
		if info, err := os.Stat(a.Path); err == nil && info.Mode().IsRegular() {
			s.mod, s.size = info.ModTime().UnixNano(), info.Size()
			if stat, ok := info.Sys().(*syscall.Stat_t); ok {
				s.inode, s.dev = stat.Ino, stat.Dev
			}
		}
		out = append(out, s)
	}
	return out
}

type Visual struct {
	Thumbs []*image.RGBA
	Wave   []float32
}

var blackPicture = func() *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, previewWidth, previewHeight))
	for i := 3; i < len(im.Pix); i += 4 {
		im.Pix[i] = 255
	}
	return im
}()

type previewPool struct {
	readers map[int]*Preview
	order   []int
	proxies map[int]*proxy
}

func (p *previewPool) frame(project edit.Project, frame int) (picture, error) {
	c, n, ok := project.Sample(frame)
	if !ok {
		return picture{blackPicture, -1}, nil
	}
	a, _ := project.Asset(c.Asset)
	r := p.readers[a.ID]
	if r == nil {
		if len(p.order) == 2 {
			id := p.order[0]
			p.readers[id].source.reader.Close()
			delete(p.readers, id)
			p.order = p.order[1:]
		}
		var err error
		r, err = newPreview(a.Path)
		if err != nil {
			return picture{}, err
		}
		p.readers[a.ID] = r
	} else {
		i := slices.Index(p.order, a.ID)
		p.order = slices.Delete(p.order, i, i+1)
	}
	p.order = append(p.order, a.ID)
	r.proxy = p.proxies[a.ID]
	return r.at(sourcePTS(n, r.source.info), true)
}

type proxyReady struct {
	id    int
	proxy *proxy
}

func openSession(assets []sourceStamp, previous <-chan struct{}, wake func()) *session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{make(chan request, 1), make(chan update, 16), cancel, make(chan struct{})}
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
		pool := previewPool{readers: make(map[int]*Preview), proxies: make(map[int]*proxy)}
		ready := make(chan proxyReady)
		var workers sync.WaitGroup
		defer func() {
			workers.Wait()
			for _, v := range pool.readers {
				v.source.reader.Close()
			}
			for _, p := range pool.proxies {
				p.close()
			}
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
				if asset.size < 0 {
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
		for {
			select {
			case <-ctx.Done():
				return
			case r := <-ready:
				pool.proxies[r.id] = r.proxy
				send(update{asset: r.id, proxy: true})
			case op := <-s.in:
				pic, err := pool.frame(op.project, op.frame)
				send(update{frame: pic, serial: op.serial, err: err})
				c, _, _ := op.project.Sample(op.frame)
				if pool.proxies[c.Asset] != nil {
					for _, offset := range []int{1, -1, 2} {
						next, _, _ := op.project.Sample(op.frame + offset)
						if ctx.Err() != nil || len(s.in) > 0 {
							break
						}
						if pool.proxies[next.Asset] != nil {
							_, _ = pool.frame(op.project, op.frame+offset)
						}
					}
				}
			}
		}
	}()
	return s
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
		visual := &Visual{Thumbs: makeThumbs(ctx, a.Asset)}
		send(update{asset: a.ID, visual: visual})
		need := int64(a.Frames) * frameSamples * 4
		if need > budget {
			continue
		}
		info, _, err := Probe(a.Path)
		if err == nil {
			paths[a.ID], err = audioFile(ctx, a.Path, info.StartUS, a.Frames, "")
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
	const w, h, count = 96, 54, 6
	v, err := newRenderSource(a.Path, w, h)
	if err != nil {
		return nil
	}
	defer v.reader.Close()
	var images []*image.RGBA
	for i := range count {
		if ctx.Err() != nil {
			return nil
		}
		n := a.Frames * (2*i + 1) / (2 * count)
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

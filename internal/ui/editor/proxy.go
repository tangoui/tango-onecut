//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"image"
	"io"
	"os"
	"slices"
	"sort"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

const maxProxy = 192 << 20
const maxProxyFrames = 120_000

type proxyFrame struct {
	pts, offset int64
	size        int64
}

// proxy is an all-intra frame store. Independent deflate blocks retain the
// lower-resolution pixels exactly and resume at the original source PTS.
type proxy struct {
	file   *os.File
	frames []proxyFrame
	end    int64
}

func (p *proxy) close() {
	_ = p.file.Close()
	_ = os.Remove(p.file.Name())
}

func makeProxy(ctx context.Context, source, dir string) (*proxy, error) {
	return makeProxyBudget(ctx, source, dir, maxProxy)
}

func makeProxyBudget(ctx context.Context, source, dir string, budget int64) (*proxy, error) {
	return encodeProxy(ctx, source, dir, budget, 0, 0, nil)
}

func encodeProxy(ctx context.Context, source, dir string, budget, start, end int64, progress func(float64)) (*proxy, error) {
	r, err := engine.OpenReaderSize(source, previewWidth, previewHeight)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	f, err := os.CreateTemp(dir, ".frames-*.proxy")
	if err != nil {
		return nil, err
	}
	p := &proxy{file: f, end: end}
	success := false
	defer func() {
		if !success {
			p.close()
		}
	}()
	var packed bytes.Buffer
	writer, err := flate.NewWriter(&packed, flate.BestSpeed)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, previewBytes)
	var offset int64
	var prior int64 = -1
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var pts int64
		if len(p.frames) == 0 && start > 0 {
			pts, err = r.At(start, true, raw)
		} else {
			pts, err = r.Next(raw)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if end > 0 && pts >= end {
			break
		}
		if prior == pts && end > 0 {
			continue
		}
		if prior >= pts {
			return nil, apptext.Error("素材的显示时间戳不连续，继续使用原片预览")
		}
		prior = pts
		packed.Reset()
		writer.Reset(&packed)
		if _, err := writer.Write(raw); err != nil {
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		n := int64(packed.Len())
		if offset+n > budget || len(p.frames) >= maxProxyFrames {
			return nil, apptext.Error("素材超过代理缓存上限，继续使用原片预览")
		}
		if _, err := f.Write(packed.Bytes()); err != nil {
			return nil, err
		}
		p.frames = append(p.frames, proxyFrame{pts, offset, n})
		offset += n
		if progress != nil {
			first := p.frames[0].pts
			progress(.8 * clampUnit(float64(pts-first)/float64(max(1, end-first))))
		}
	}
	if len(p.frames) == 0 {
		return nil, apptext.Error("代理没有可用视频帧")
	}
	success = true
	return p, nil
}

func (p *proxy) size() int64 {
	info, err := p.file.Stat()
	if err != nil {
		return 0
	}
	return info.Size()
}

func makeReverseProxy(ctx context.Context, a edit.Asset, item edit.Item, progress func(float64)) (*proxy, error) {
	pos := func(at int) int64 { return int64(at) * 1_000_000 / (100 * edit.FPS) }
	forward, err := encodeProxy(ctx, a.Path, "", maxProxy, pos(item.SourceStart()), pos(item.SourceStart()+item.SourceSpan()), progress)
	if err != nil {
		return nil, err
	}
	defer forward.close()
	file, err := os.CreateTemp("", ".onecut-reverse-*.proxy")
	if err != nil {
		return nil, err
	}
	out := &proxy{file: file, frames: slices.Clone(forward.frames), end: forward.end}
	var offset int64
	for i := len(out.frames) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			out.close()
			return nil, err
		}
		frame := &out.frames[i]
		if _, err := io.Copy(file, io.NewSectionReader(forward.file, frame.offset, frame.size)); err != nil {
			out.close()
			return nil, err
		}
		frame.offset = offset
		offset += frame.size
		progress(.8 + .2*float64(len(out.frames)-i)/float64(len(out.frames)))
	}
	return out, nil
}

func (p *proxy) read(target int64, buf []byte) (int64, error) {
	index := sort.Search(len(p.frames), func(i int) bool { return p.frames[i].pts > target })
	if index == 0 || p.end > 0 && target >= p.end {
		return 0, apptext.Error("代理找不到覆盖目标的帧")
	}
	f := p.frames[index-1]
	reader := flate.NewReader(io.NewSectionReader(p.file, f.offset, f.size))
	_, err := io.ReadFull(reader, buf)
	return f.pts, errors.Join(err, reader.Close())
}

type picture struct {
	img    *image.RGBA
	pts    int64
	planes *engine.VideoPlanes
}

type cachedPicture struct {
	target int64
	pic    picture
}

type Preview struct {
	source        *renderSource
	proxy         *proxy
	cache         []cachedPicture
	width, height int
}

func newPreview(path string) (*Preview, error) {
	return newPreviewSize(path, previewWidth, previewHeight)
}

func newPreviewSize(path string, w, h int) (*Preview, error) {
	source, err := newRenderSource(path, w, h)
	if err != nil {
		return nil, err
	}
	return &Preview{source: source, width: w, height: h}, nil
}

func (v *Preview) close() {
	v.source.reader.Close()
	if v.proxy != nil {
		v.proxy.close()
	}
}

func (v *Preview) frame(p edit.Project, number int) (picture, error) {
	target, err := sourceTime(p, number, v.source.info)
	if err != nil {
		return picture{}, err
	}
	return v.at(target, true)
}

func (v *Preview) at(target int64, allowCache bool) (picture, error) {
	return v.read(target, allowCache, false)
}

func (v *Preview) read(target int64, allowCache, planar bool) (picture, error) {
	return v.readFitted(target, allowCache, planar, false)
}

func (v *Preview) readFitted(target int64, allowCache, planar, content bool) (picture, error) {
	size := image.Pt(v.width, v.height)
	decode := v.source.reader.AtRGBA
	if content && v.proxy == nil {
		size = v.source.reader.ContentSize()
		decode = v.source.reader.AtContentRGBA
	}
	if allowCache {
		for _, c := range v.cache {
			if c.target == target && (c.pic.planes != nil && planar ||
				c.pic.img != nil && c.pic.img.Bounds().Size() == size) {
				return c.pic, nil
			}
		}
	}
	if planar && v.proxy == nil && v.source.info.Width == v.width && v.source.info.Height == v.height {
		seek := v.source.needsSeek(target)
		stop := decodeTimer(seek)
		planes, pts, err := v.source.reader.AtNV12(target, seek)
		stop()
		if err != nil {
			return picture{}, err
		}
		v.source.last = target
		if planes != nil {
			pic := picture{pts: pts, planes: planes}
			v.remember(target, pic, 2)
			return pic, nil
		}
	}
	raw := make([]byte, size.X*size.Y*4)
	var pts int64
	var err error
	var img *image.RGBA
	if v.proxy != nil {
		pts, err = v.proxy.read(target, raw)
		if err == nil {
			img = frameImageSized(raw, v.width, v.height)
		}
	} else {
		pts, err = v.source.readPixels(target, raw, decode)
		img = &image.RGBA{Pix: raw, Stride: size.X * 4, Rect: image.Rectangle{Max: size}}
	}
	if err != nil {
		return picture{}, err
	}
	pic := picture{img: img, pts: pts}
	if allowCache {
		limit := 8
		if len(raw) > previewBytes {
			limit = 2
		}
		v.remember(target, pic, limit)
	}
	return pic, nil
}

func (v *Preview) remember(target int64, pic picture, limit int) {
	if len(v.cache) >= limit {
		v.cache = slices.Delete(v.cache, 0, len(v.cache)-limit+1)
	}
	v.cache = append(v.cache, cachedPicture{target, pic})
}

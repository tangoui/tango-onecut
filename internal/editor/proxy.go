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

	"yijian/internal/edit"
	"yijian/spike/engine"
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
}

func (p *proxy) close() {
	_ = p.file.Close()
	_ = os.Remove(p.file.Name())
}

func makeProxy(ctx context.Context, source, dir string) (*proxy, error) {
	return makeProxyBudget(ctx, source, dir, maxProxy)
}

func makeProxyBudget(ctx context.Context, source, dir string, budget int64) (*proxy, error) {
	r, err := engine.OpenReaderSize(source, previewWidth, previewHeight)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	f, err := os.CreateTemp(dir, ".frames-*.proxy")
	if err != nil {
		return nil, err
	}
	p := &proxy{file: f}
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
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pts, err := r.Next(raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if n := len(p.frames); n > 0 && p.frames[n-1].pts >= pts {
			return nil, errors.New("素材的显示时间戳不连续，继续使用原片预览")
		}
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
			return nil, errors.New("素材超过代理缓存上限，继续使用原片预览")
		}
		if _, err := f.Write(packed.Bytes()); err != nil {
			return nil, err
		}
		p.frames = append(p.frames, proxyFrame{pts, offset, n})
		offset += n
	}
	if len(p.frames) == 0 {
		return nil, errors.New("代理没有可用视频帧")
	}
	success = true
	return p, nil
}

func (p *proxy) size() int64 {
	last := p.frames[len(p.frames)-1]
	return last.offset + last.size
}

func (p *proxy) read(target int64, buf []byte) (int64, error) {
	index := sort.Search(len(p.frames), func(i int) bool { return p.frames[i].pts > target })
	if index == 0 {
		return 0, errors.New("代理找不到覆盖目标的帧")
	}
	f := p.frames[index-1]
	reader := flate.NewReader(io.NewSectionReader(p.file, f.offset, f.size))
	_, err := io.ReadFull(reader, buf)
	return f.pts, errors.Join(err, reader.Close())
}

type picture struct {
	img *image.RGBA
	pts int64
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
	if allowCache {
		for _, c := range v.cache {
			if c.target == target {
				return c.pic, nil
			}
		}
	}
	raw := make([]byte, v.width*v.height*4)
	var pts int64
	var err error
	var img *image.RGBA
	if v.proxy != nil {
		pts, err = v.proxy.read(target, raw)
		if err == nil {
			img = frameImageSized(raw, v.width, v.height)
		}
	} else {
		pts, err = v.source.readPixels(target, raw, v.source.reader.AtRGBA)
		img = &image.RGBA{Pix: raw, Stride: v.width * 4, Rect: image.Rect(0, 0, v.width, v.height)}
	}
	if err != nil {
		return picture{}, err
	}
	pic := picture{img, pts}
	if allowCache {
		limit := 8
		if len(raw) > previewBytes {
			limit = 2
		}
		if len(v.cache) >= limit {
			v.cache = slices.Delete(v.cache, 0, 1)
		}
		v.cache = append(v.cache, cachedPicture{target, pic})
	}
	return pic, nil
}

//go:build cgo && (windows || (linux && !android))

package engine

import (
	"image"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/apptext"
)

type PreviewSurface struct {
	size  image.Point
	frame paint.WindowVideoFrame
}

func (s *PreviewSurface) Size() image.Point { return s.size }

func NewPreviewSurface(*image.RGBA) *PreviewSurface { return nil }

func (s *PreviewSurface) Texture(r geom.Rect, gen uint64) paint.ExternalTexture {
	return paint.ExternalTexture{W: s.size.X, H: s.size.Y, Rect: r, Gen: gen, Video: &s.frame}
}

type windowComposition interface {
	paint.WindowVideoSession
	draw(paint.WindowVideoTarget, []VideoLayer) error
}

type WindowPreview struct {
	source paint.WindowVideoSource
	status func(string)
	planar atomic.Bool
}

func NewWindowPreview(status func(string)) *WindowPreview {
	p := &WindowPreview{status: status}
	p.source.Open = func(ctx paint.WindowVideoContext) (paint.WindowVideoSession, error) {
		s, err := openWindowComposition(ctx)
		renderer := strings.ToLower(ctx.GLRenderer)
		software := strings.Contains(renderer, "llvmpipe") || strings.Contains(renderer, "softpipe") ||
			strings.Contains(renderer, "swrast") || strings.Contains(renderer, "swiftshader") ||
			strings.Contains(renderer, "software rasterizer")
		p.planar.Store(err == nil && !software)
		return s, err
	}
	return p
}

func (p *WindowPreview) Planar() bool { return p.planar.Load() }

func (p *WindowPreview) Surface(size image.Point, layers []VideoLayer, fallback func() *image.RGBA) *PreviewSurface {
	pixels := sync.OnceValue(fallback)
	return &PreviewSurface{size: size, frame: paint.WindowVideoFrame{
		Source: &p.source,
		Draw: func(session paint.WindowVideoSession, target paint.WindowVideoTarget) error {
			if len(layers) > MaxVideoLayers {
				return apptext.Errorf("预览图层超出上限 %d", MaxVideoLayers)
			}
			if err := session.(windowComposition).draw(target, layers); err != nil {
				return err
			}
			if p.status != nil {
				p.status(windowCompositionName)
			}
			return nil
		},
		CPU: func(reason string) *image.RGBA {
			if p.status != nil {
				p.status("CPU · " + reason)
			}
			return pixels()
		},
	}}
}

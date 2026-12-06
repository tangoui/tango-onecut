//go:build cgo && (windows || (linux && !android))

package engine

import (
	"errors"
	"image"
	"math"
	"runtime"
	"sync"
)

type LayerParams [12]float32

type sample struct {
	lo, hi int
	weight float32
}

type cpuLayer struct {
	img  *image.RGBA
	p    LayerParams
	x, y []sample
}

type Composition struct {
	width, height int
	layers        [7]cpuLayer
}

func OpenComposition(width, height int) (*Composition, error) {
	if width <= 0 || height <= 0 {
		return nil, errors.New("无效的合成画布")
	}
	return &Composition{width: width, height: height}, nil
}

func (c *Composition) Close() { clear(c.layers[:]) }

func axis(samples []sample, dst, src int, center, size float32) []sample {
	if cap(samples) < dst {
		samples = make([]sample, dst)
	}
	samples = samples[:dst]
	for i := range samples {
		u := ((float32(i)+.5)/float32(dst)-center)/size + .5
		if size <= 0 || u < 0 || u >= 1 {
			samples[i] = sample{lo: -1}
			continue
		}
		pos := min(float32(src-1), max(0, u*float32(src)-.5))
		lo := int(pos)
		samples[i] = sample{lo, min(lo+1, src-1), pos - float32(lo)}
	}
	return samples
}

func (c *Composition) Layer(index int, img *image.RGBA, params LayerParams) error {
	if index < 0 || index >= len(c.layers) || img.Rect.Empty() {
		return errors.New("无效的合成图层")
	}
	layer := &c.layers[index]
	layer.x = axis(layer.x, c.width, img.Rect.Dx(), params[0], params[2])
	layer.y = axis(layer.y, c.height, img.Rect.Dy(), params[1], params[3])
	layer.img, layer.p = img, params
	return nil
}

func (l *cpuLayer) over(out *[3]float32, x, y int) {
	a, b := l.x[x], l.y[y]
	if a.lo < 0 || b.lo < 0 {
		return
	}
	src := l.img.Pix
	tl, tr := b.lo*l.img.Stride+4*a.lo, b.lo*l.img.Stride+4*a.hi
	bl, br := b.hi*l.img.Stride+4*a.lo, b.hi*l.img.Stride+4*a.hi
	var rgba [4]float32
	for c := range rgba {
		top := float32(src[tl+c])*(1-a.weight) + float32(src[tr+c])*a.weight
		bottom := float32(src[bl+c])*(1-a.weight) + float32(src[br+c])*a.weight
		rgba[c] = top*(1-b.weight) + bottom*b.weight
	}
	p := l.p
	if p[9] > .5 && rgba[3] > 0 {
		luma := (rgba[0]*.2126 + rgba[1]*.7152 + rgba[2]*.0722) / rgba[3]
		for i, warm := range [3]float32{.07, .02, -.06} {
			value := luma*(1-p[5]) + rgba[i]/rgba[3]*p[5] + p[6] + p[7]*warm
			rgba[i] = min(1, max(0, value)) * rgba[3]
		}
	}
	keep := float32(1)
	if p[8] <= .5 {
		keep -= rgba[3] * p[4] / 255
	}
	for i := range out {
		out[i] = rgba[i]*p[4] + out[i]*keep
	}
}

func (c *Composition) Render(count int, dst []byte) error {
	if count < 0 || count > len(c.layers) || len(dst) != c.width*c.height*4 {
		return errors.New("无效的合成输出")
	}
	for i := range count {
		if c.layers[i].img == nil {
			return errors.New("缺少合成图层")
		}
	}
	workers := min(runtime.GOMAXPROCS(0), 8, c.height)
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for y := c.height * worker / workers; y < c.height*(worker+1)/workers; y++ {
				for x := range c.width {
					var rgb [3]float32
					for i := range count {
						c.layers[i].over(&rgb, x, y)
					}
					p := dst[(y*c.width+x)*4:]
					for i, component := range rgb {
						p[i] = byte(math.Round(float64(min(255, max(0, component)))))
					}
					p[3] = 255
				}
			}
		})
	}
	group.Wait()
	return nil
}

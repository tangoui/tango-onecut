//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"
	"runtime"
	"sync"

	"onecut/internal/core/apptext"
)

type sample struct {
	lo, hi int
	weight float32
}

type cpuLayer struct {
	img      *image.RGBA
	grade    *GradeTable
	p        LayerParams
	x, y     []sample
	x0, x1   int
	direct   bool
	extended bool
}

type CPUComposition struct {
	width, height int
	layers        [MaxVideoLayers]cpuLayer
	scratch       [2]*image.RGBA
}

func OpenCPUComposition(width, height int) (*CPUComposition, error) {
	if width <= 0 || height <= 0 {
		return nil, apptext.Error("无效的合成画布")
	}
	return &CPUComposition{width: width, height: height}, nil
}

func (c *CPUComposition) Close() {
	clear(c.layers[:])
	clear(c.scratch[:])
}

func axis(samples []sample, dst, src int, center, size float32) []sample {
	if cap(samples) < dst {
		samples = make([]sample, dst)
	}
	samples = samples[:dst]
	if dst == src && center == .5 && size == 1 {
		for i := range samples {
			samples[i] = sample{lo: i, hi: i}
		}
		return samples
	}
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

func (c *CPUComposition) Layer(index int, img *image.RGBA, params LayerParams) error {
	return c.layer(index, img, params, nil)
}

func (c *CPUComposition) layer(index int, img *image.RGBA, params LayerParams, grade *GradeTable) error {
	if index < 0 || index >= len(c.layers) || img.Rect.Empty() {
		return apptext.Error("无效的合成图层")
	}
	layer := &c.layers[index]
	layer.x = axis(layer.x, c.width, img.Rect.Dx(), params[0], params[2])
	layer.y = axis(layer.y, c.height, img.Rect.Dy(), params[1], params[3])
	layer.img, layer.p = img, params
	layer.grade = grade
	legacy := params
	clear(legacy[10:])
	layer.extended = params != legacy || grade != nil
	layer.x0, layer.x1 = 0, len(layer.x)
	for layer.x0 < layer.x1 && layer.x[layer.x0].lo < 0 {
		layer.x0++
	}
	for layer.x1 > layer.x0 && layer.x[layer.x1-1].lo < 0 {
		layer.x1--
	}
	layer.direct = img.Rect.Size() == image.Pt(c.width, c.height) &&
		params[0] == .5 && params[1] == .5 && params[2] == 1 && params[3] == 1 &&
		params[4] == 1 && params[9] <= .5 && !layer.extended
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
	ax, ay := 1-a.weight, 1-b.weight
	for i := range rgba {
		top := float32(src[tl+i])*ax + float32(src[tr+i])*a.weight
		bottom := float32(src[bl+i])*ax + float32(src[br+i])*a.weight
		rgba[i] = top*ay + bottom*b.weight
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

func (c *CPUComposition) Render(count int, dst []byte) error {
	if count < 0 || count > len(c.layers) || len(dst) != c.width*c.height*4 {
		return apptext.Error("无效的合成输出")
	}
	for i := range count {
		if c.layers[i].img == nil {
			return apptext.Error("缺少合成图层")
		}
	}
	first := 0
	if count > 0 && c.layers[0].direct {
		first = 1
	}
	workers := min(runtime.GOMAXPROCS(0), 8, c.height)
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for y := c.height * worker / workers; y < c.height*(worker+1)/workers; y++ {
				c.renderRow(dst[y*c.width*4:][:c.width*4], y, first, count)
			}
		})
	}
	group.Wait()
	return nil
}

func (c *CPUComposition) renderRow(row []byte, y, first, count int) {
	if first == 1 {
		base := c.layers[0].img
		copy(row, base.Pix[y*base.Stride:][:len(row)])
	} else {
		clear(row)
	}
	for i := 3; i < len(row); i += 4 {
		row[i] = 255
	}

	// Only visit pixels within the active layers on this scanline. Composite
	// in float until the final store so multiple translucent layers round once.
	var active [MaxVideoLayers]*cpuLayer
	n, lo, hi := 0, c.width, 0
	for i := first; i < count; i++ {
		layer := &c.layers[i]
		if layer.extended {
			active[n] = layer
			n++
			lo, hi = 0, c.width
			continue
		}
		if layer.y[y].lo < 0 || layer.x0 == layer.x1 {
			continue
		}
		active[n] = layer
		n++
		lo, hi = min(lo, layer.x0), max(hi, layer.x1)
	}
	for x := lo; x < hi; x++ {
		p := (*[4]byte)(row[x*4:])
		rgb := [3]float32{float32(p[0]), float32(p[1]), float32(p[2])}
		for _, layer := range active[:n] {
			if layer.extended {
				layer.overExtended(&rgb, x, y, c.width, c.height)
			} else {
				layer.over(&rgb, x, y)
			}
		}
		for i, component := range rgb {
			p[i] = byte(float64(min(255, max(0, component))) + .5)
		}
	}
}

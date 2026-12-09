//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"math"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type maskPoint struct{ x, y float64 }

func layerCutout(c edit.Item, bounds image.Rectangle) *engine.LayerCutout {
	g := maskGeometry(c.Mask, bounds)
	k := newChromaFilter(c.Chroma)
	shape := 0
	switch g.kind {
	case "linear":
		shape = 1
	case "mirror":
		shape = 2
	case "circle":
		shape = 3
	case "rectangle":
		shape = 4
	case "star", "heart":
		shape = 5
	}
	if g.invert {
		shape = -shape
	}
	cutout := &engine.LayerCutout{
		Bounds:   [4]float32{float32(bounds.Min.X), float32(bounds.Min.Y), float32(bounds.Max.X), float32(bounds.Max.Y)},
		Shape:    [4]float32{float32(g.center.x), float32(g.center.y), float32(g.size.x), float32(g.size.y)},
		Rotation: [4]float32{float32(g.cos), float32(g.sin), float32(g.feather), float32(g.radius)},
		Spill:    [4]float32{float32(shape), float32(len(g.vertices)), float32(k.channel), float32(k.spill)},
		CPUImage: func(img *image.RGBA) *image.RGBA { return cutoutPixels(img, bounds, g, nil, c.Chroma) },
	}
	if c.Chroma.Enabled {
		cutout.Key = [4]float32{float32(k.cb), float32(k.cr), float32(k.innerSq), float32(k.outerSq)}
	}
	for i, v := range g.vertices {
		cutout.Vertices[i/2][i%2*2] = float32(v.x)
		cutout.Vertices[i/2][i%2*2+1] = float32(v.y)
	}
	return cutout
}

type maskShape struct {
	kind            string
	center, size    maskPoint
	cos, sin        float64
	feather, radius float64
	invert          bool
	vertices        []maskPoint
}

func maskGeometry(m edit.Mask, bounds image.Rectangle) maskShape {
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	angle := float64(m.Rotation) * math.Pi / 180
	g := maskShape{
		kind: m.Kind, center: maskPoint{float64(bounds.Min.X) + w*(.5+float64(m.X)/100), float64(bounds.Min.Y) + h*(.5+float64(m.Y)/100)},
		size: maskPoint{max(.5, w*float64(m.Width)/200), max(.5, h*float64(m.Height)/200)},
		cos:  math.Cos(angle), sin: math.Sin(angle), feather: max(1, min(w, h)*float64(m.Feather)/200), invert: m.Invert,
	}
	g.radius = min(g.size.x, g.size.y) * float64(m.Round) / 100
	switch m.Kind {
	case "star":
		for i := range 10 {
			a := math.Pi*float64(i)/5 - math.Pi/2
			r := 1.0
			if i%2 != 0 {
				r = .44
			}
			g.vertices = append(g.vertices, maskPoint{g.size.x * r * math.Cos(a), g.size.y * r * math.Sin(a)})
		}
	case "heart":
		for i := range 32 {
			a := 2 * math.Pi * float64(i) / 32
			x := math.Sin(a)
			y := 13*math.Cos(a) - 5*math.Cos(2*a) - 2*math.Cos(3*a) - math.Cos(4*a)
			g.vertices = append(g.vertices, maskPoint{g.size.x * x * x * x, -g.size.y * (y + 2) / 15})
		}
	}
	return g
}

func (g maskShape) alpha(x, y int) byte {
	dx, dy := float64(x)+.5-g.center.x, float64(y)+.5-g.center.y
	u, v := dx*g.cos+dy*g.sin, -dx*g.sin+dy*g.cos
	var distance float64
	switch g.kind {
	case "linear":
		distance = -v
	case "mirror":
		distance = math.Abs(v) - g.size.y
	case "circle":
		a, b := u/g.size.x, v/g.size.y
		distance = (math.Sqrt(a*a+b*b) - 1) * min(g.size.x, g.size.y)
	case "rectangle":
		a, b := math.Abs(u)-g.size.x+g.radius, math.Abs(v)-g.size.y+g.radius
		distance = math.Hypot(max(0, a), max(0, b)) + min(0, max(a, b)) - g.radius
	case "star", "heart":
		distance = polygonDistance(g.vertices, u, v)
	default:
		return 255
	}
	f := clampUnit(.5 - distance/g.feather)
	a := byte(math.Round(255 * f * f * (3 - 2*f)))
	if g.invert {
		return 255 - a
	}
	return a
}

func polygonDistance(vertices []maskPoint, x, y float64) float64 {
	best := math.Inf(1)
	inside := false
	a := vertices[len(vertices)-1]
	for _, b := range vertices {
		dx, dy := b.x-a.x, b.y-a.y
		px, py := x-a.x, y-a.y
		t := clampUnit((px*dx + py*dy) / (dx*dx + dy*dy))
		ex, ey := px-t*dx, py-t*dy
		best = min(best, ex*ex+ey*ey)
		if (a.y > y) != (b.y > y) && x < a.x+dx*(y-a.y)/dy {
			inside = !inside
		}
		a = b
	}
	if inside {
		return -math.Sqrt(best)
	}
	return math.Sqrt(best)
}

type chromaFilter struct {
	cb, cr           int
	channel, spill   int
	innerSq, outerSq int
}

type cachedMask struct {
	config edit.Mask
	bounds image.Rectangle
	pixels []byte
}

func (r *sceneRenderer) cutout(c edit.Item, src *image.RGBA, bounds image.Rectangle) *image.RGBA {
	var alpha []byte
	if c.Mask.Kind != "" && !bounds.Empty() {
		cached, ok := r.masks[c.ID]
		if !ok || cached.config != c.Mask || cached.bounds != bounds {
			if r.masks == nil {
				r.masks = make(map[int]cachedMask)
			}
			if len(r.masks) >= 4 {
				clear(r.masks)
			}
			n := bounds.Dx() * bounds.Dy()
			pixels := cached.pixels
			if len(pixels) != n {
				pixels = make([]byte, n)
			}
			g := maskGeometry(c.Mask, bounds)
			i := 0
			for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					pixels[i] = g.alpha(x, y)
					i++
				}
			}
			cached = cachedMask{c.Mask, bounds, pixels}
			r.masks[c.ID] = cached
		}
		alpha = cached.pixels
	}
	return cutoutPixels(src, bounds, maskShape{}, alpha, c.Chroma)
}

func newChromaFilter(k edit.Chroma) chromaFilter {
	r, g, b := int(k.Color>>16&255), int(k.Color>>8&255), int(k.Color&255)
	cb, cr := chromaComponents(r, g, b)
	dominant := 0
	switch {
	case g > r && g >= b:
		dominant = 1
	case b > r && b > g:
		dominant = 2
	}
	spill := k.Spill
	if max(r, g, b)-min(r, g, b) < 12 {
		spill = 0
	}
	inner := 2 + k.Strength*165/100
	outer := inner + 1 + k.Smooth*72/100
	return chromaFilter{cb, cr, dominant, spill, inner * inner, outer * outer}
}

func chromaComponents(r, g, b int) (int, int) {
	return (-43*r - 85*g + 128*b) >> 8, (128*r - 107*g - 21*b) >> 8
}

func (k chromaFilter) apply(r, g, b int) ([3]int, int) {
	cb, cr := chromaComponents(r, g, b)
	u, v := cb-k.cb, cr-k.cr
	distance := u*u + v*v
	rgb := [3]int{r, g, b}
	if distance <= k.innerSq {
		return rgb, 0
	}
	alpha := 255
	if distance < k.outerSq {
		n := (distance - k.innerSq) * 255 / (k.outerSq - k.innerSq)
		alpha = n * n * (765 - 2*n) / (255 * 255)
	}
	ch := k.channel
	excess := max(0, rgb[ch]-max(rgb[(ch+1)%3], rgb[(ch+2)%3]))
	rgb[ch] -= excess * k.spill / 100
	return rgb, alpha
}

func applyCutouts(src *image.RGBA, bounds image.Rectangle, mask edit.Mask, key edit.Chroma) *image.RGBA {
	return cutoutPixels(src, bounds, maskGeometry(mask, bounds), nil, key)
}

func cutoutPixels(src *image.RGBA, bounds image.Rectangle, geometry maskShape, mask []byte, key edit.Chroma) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	chroma := newChromaFilter(key)
	width := bounds.Dx()
	maskAt := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		from := src.PixOffset(bounds.Min.X, y)
		to := dst.PixOffset(bounds.Min.X, y)
		input := src.Pix[from : from+width*4]
		output := dst.Pix[to : to+width*4]
		for x, offset := bounds.Min.X, 0; x < bounds.Max.X; x, offset = x+1, offset+4 {
			a := 255
			if mask != nil {
				a = int(mask[maskAt])
				maskAt++
			} else if geometry.kind != "" {
				a = int(geometry.alpha(x, y))
			}
			if a == 0 {
				continue
			}
			in, out := input[offset:offset+4], output[offset:offset+4]
			if !key.Enabled && a == 255 {
				copy(out, in)
				continue
			}
			rgb := [3]int{int(in[0]), int(in[1]), int(in[2])}
			if key.Enabled {
				var keyed int
				rgb, keyed = chroma.apply(rgb[0], rgb[1], rgb[2])
				if keyed == 0 {
					continue
				}
				a = (a*keyed + 127) / 255
			}
			if a == 255 {
				out[0], out[1], out[2], out[3] = byte(rgb[0]), byte(rgb[1]), byte(rgb[2]), in[3]
				continue
			}
			out[0] = byte((rgb[0]*a + 127) / 255)
			out[1] = byte((rgb[1]*a + 127) / 255)
			out[2] = byte((rgb[2]*a + 127) / 255)
			out[3] = byte((int(in[3])*a + 127) / 255)
		}
	}
	return dst
}

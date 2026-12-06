//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"
	"math"
)

func linearRGBA(img *image.RGBA, u, v float32) [4]float32 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x := min(float32(w-1), max(0, u*float32(w)-.5))
	y := min(float32(h-1), max(0, v*float32(h)-.5))
	x0, y0 := int(x), int(y)
	dx, dy := x-float32(x0), y-float32(y0)
	x1, y1 := min(w-1, x0+1), min(h-1, y0+1)
	a, b := y0*img.Stride+x0*4, y0*img.Stride+x1*4
	c, d := y1*img.Stride+x0*4, y1*img.Stride+x1*4
	var rgba [4]float32
	for ch := range rgba {
		top := float32(img.Pix[a+ch])*(1-dx) + float32(img.Pix[b+ch])*dx
		bottom := float32(img.Pix[c+ch])*(1-dx) + float32(img.Pix[d+ch])*dx
		rgba[ch] = (top*(1-dy) + bottom*dy) / 255
	}
	return rgba
}

func (l *cpuLayer) overExtended(out *[3]float32, x, y, w, h int) {
	p := &l.p
	px, py := (float32(x)+.5)/float32(w), (float32(y)+.5)/float32(h)
	if wipe := p[29]; wipe != 0 {
		at := px
		if wipe < -1.5 || wipe > 1.5 {
			at = py
		}
		if wipe < 0 {
			at = 1 - at
		}
		if at >= p[30] {
			return
		}
	}
	dx, dy := px-p[0], py-p[1]
	if p[12] != 0 || p[13] != 0 {
		cs, sn := 1+p[12], p[13]
		aspect := float32(w) / float32(h)
		dx, dy = cs*dx+sn*dy/aspect, cs*dy-sn*dx*aspect
	}
	u, v := dx/p[2]+.5, dy/p[3]+.5
	if u < p[16] || v < p[17] || u >= 1-p[18] || v >= 1-p[19] {
		return
	}
	opacity := p[4]
	if p[LayerRadius] > 0 {
		opacity *= roundAlpha(u, v, float32(w)*p[2], float32(h)*p[3], p)
		if opacity == 0 {
			return
		}
	}
	if p[14] > .5 {
		u = 1 - u
	}
	if p[15] > .5 {
		v = 1 - v
	}
	rgba := linearRGBA(l.img, u, v)
	if p[11] > 0 || p[27] > 0 {
		sx := max(1, p[11]) / (float32(w) * p[2])
		sy := max(1, p[11]) / (float32(h) * p[3])
		a, b := linearRGBA(l.img, u+sx, v), linearRGBA(l.img, u-sx, v)
		c, d := linearRGBA(l.img, u, v+sy), linearRGBA(l.img, u, v-sy)
		t := min(.85, p[11])
		for i := range rgba {
			s := (a[i] + b[i] + c[i] + d[i]) * .25
			rgba[i] += t * (s - rgba[i])
			if i < 3 && p[27] > 0 {
				rgba[i] = min(rgba[3], max(0, rgba[i]+p[27]*(rgba[i]-s)))
			}
		}
	}
	if p[9] > .5 && rgba[3] > 0 {
		lum := (rgba[0]*.2126 + rgba[1]*.7152 + rgba[2]*.0722) / rgba[3]
		shadows := 1 - lum
		lift := p[22]*shadows*shadows + p[23]*lum*lum
		u, v := u-.5, v-.5
		shade := 1 - p[28]*min(1, 2*(u*u+v*v))
		for i, warm := range [3]float32{.07, .02, -.06} {
			straight := lum*(1-p[5]) + rgba[i]/rgba[3]*p[5] + p[6] + p[7]*warm + p[24+i]
			straight = ((straight-.5)*(1+p[20]) + .5 + lift) * shade
			rgba[i] = min(1, max(0, straight)) * rgba[3]
		}
	}
	if l.grade != nil && rgba[3] > 0 {
		l.grade.apply(&rgba)
	}
	keep := float32(1)
	if p[8] <= .5 {
		keep -= rgba[3] * opacity
	}
	for i := range out {
		front := rgba[i]
		if p[10] > .5 && rgba[3] > 0 {
			front = blendChannel(front/rgba[3], min(1, max(0, out[i]/255)), int(p[10])) * rgba[3]
		}
		out[i] = front*opacity*255 + out[i]*keep
	}
}

func roundAlpha(u, v, w, h float32, p *LayerParams) float32 {
	hw, hh := (1-p[16]-p[18])*w*.5, (1-p[17]-p[19])*h*.5
	radius := min(hw, hh) * p[LayerRadius]
	x, y := (u-(.5+(p[16]-p[18])*.5))*w, (v-(.5+(p[17]-p[19])*.5))*h
	qx := float32(math.Abs(float64(x))) - hw + radius
	qy := float32(math.Abs(float64(y))) - hh + radius
	dx, dy := max(qx, 0), max(qy, 0)
	distance := float32(math.Sqrt(float64(dx*dx+dy*dy))) + min(0, max(qx, qy)) - radius
	return min(1, max(0, .5-distance))
}

func blendChannel(front, back float32, mode int) float32 {
	switch mode {
	case 1:
		return front + back - front*back
	case 2:
		return front * back
	case 3:
		if back < .5 {
			return 2 * front * back
		}
		return 1 - 2*(1-front)*(1-back)
	case 4:
		return max(front, back)
	default:
		return min(front, back)
	}
}

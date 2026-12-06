//go:build cgo && (darwin || windows || (linux && !android))

package engine

import "image"

type GradeTable struct {
	Pixels *image.RGBA
	Size   int
}

func NewGradeTable(n int, evaluate func(r, g, b float32) (float32, float32, float32)) *GradeTable {
	const columns = 8
	im := image.NewRGBA(image.Rect(0, 0, columns*n, (n+columns-1)/columns*n))
	step := 1 / float32(n-1)
	for b := range n {
		for g := range n {
			for r := range n {
				x, y := b%columns*n+r, b/columns*n+g
				p := im.Pix[y*im.Stride+x*4:]
				red, green, blue := evaluate(float32(r)*step, float32(g)*step, float32(b)*step)
				p[0], p[1], p[2], p[3] = gradeByte(red), gradeByte(green), gradeByte(blue), 255
			}
		}
	}
	return &GradeTable{Pixels: im, Size: n}
}

func gradeByte(n float32) byte { return byte(max(0, min(1, n))*255 + .5) }

func (t *GradeTable) apply(rgba *[4]float32) {
	n := t.Size
	a := rgba[3]
	scale := float32(n-1) / a
	x := min(float32(n-1), max(0, rgba[0]*scale))
	y := min(float32(n-1), max(0, rgba[1]*scale))
	z := min(float32(n-1), max(0, rgba[2]*scale))
	z0 := int(z)
	first := t.slice(x, y, z0)
	second := t.slice(x, y, min(n-1, z0+1))
	f := z - float32(z0)
	for ch := range 3 {
		rgba[ch] = (first[ch] + (second[ch]-first[ch])*f) * a / 255
	}
}

func (t *GradeTable) slice(x, y float32, z int) (rgb [3]float32) {
	n, im := t.Size, t.Pixels
	x0, y0 := int(x), int(y)
	x1, y1 := min(n-1, x0+1), min(n-1, y0+1)
	dx, dy := x-float32(x0), y-float32(y0)
	base := z%8*n*4 + z/8*n*im.Stride
	a, b := base+y0*im.Stride+x0*4, base+y0*im.Stride+x1*4
	c, d := base+y1*im.Stride+x0*4, base+y1*im.Stride+x1*4
	for ch := range rgb {
		top := float32(im.Pix[a+ch])*(1-dx) + float32(im.Pix[b+ch])*dx
		bottom := float32(im.Pix[c+ch])*(1-dx) + float32(im.Pix[d+ch])*dx
		rgb[ch] = top*(1-dy) + bottom*dy
	}
	return rgb
}

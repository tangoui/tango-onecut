//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"
	"runtime"
	"sync"
)

func renderEffect(src, dst *image.RGBA, effect VideoEffect) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	args := effectParameters(effect)
	var group sync.WaitGroup
	workers := min(runtime.GOMAXPROCS(0), 8, h)
	for worker := range workers {
		group.Go(func() {
			for y := h * worker / workers; y < h*(worker+1)/workers; y++ {
				for x := range w {
					rgb := effectPixel(src, x, y, w, h, effect.Kind, args)
					pixel := dst.Pix[y*dst.Stride+x*4:][:4]
					for i := range 3 {
						pixel[i] = byte(min(1, max(0, rgb[i]))*255 + .5)
					}
					pixel[3] = 255
				}
			}
		})
	}
	group.Wait()
}

func effectPixel(src *image.RGBA, x, y, w, h int, kind EffectKind, args [4]float32) [4]float32 {
	s := args[0]
	u, v := (float32(x)+.5)/float32(w), (float32(y)+.5)/float32(h)
	switch kind {
	case EffectMosaic:
		block := 1 + int(27*s+.0001)
		x, y = min(w-1, x/block*block+block/2), min(h-1, y/block*block+block/2)
	case EffectShake:
		return linearRGBA(src, u+args[2]*s*.035, v+args[3]*s*.035)
	}
	at := y*src.Stride + x*4
	rgb := [4]float32{float32(src.Pix[at]) / 255, float32(src.Pix[at+1]) / 255, float32(src.Pix[at+2]) / 255, 1}
	gain, add := float32(1), float32(0)
	switch kind {
	case EffectGaussianHorizontal, EffectGaussianVertical:
		step := float32(min(w, h)) * s * .008
		var dx, dy float32
		if kind == EffectGaussianHorizontal {
			dx = step / float32(w)
		} else {
			dy = step / float32(h)
		}
		a, b := linearRGBA(src, u+dx*1.38461538, v+dy*1.38461538), linearRGBA(src, u-dx*1.38461538, v-dy*1.38461538)
		c, d := linearRGBA(src, u+dx*3.23076923, v+dy*3.23076923), linearRGBA(src, u-dx*3.23076923, v-dy*3.23076923)
		for i := range 3 {
			rgb[i] = rgb[i]*.22702703 + (a[i]+b[i])*.31621622 + (c[i]+d[i])*.07027027
		}
	case EffectBlur:
		dx, dy := (1+9*s)/float32(w), (1+9*s)/float32(h)
		a, b := linearRGBA(src, u+dx, v), linearRGBA(src, u-dx, v)
		c, d := linearRGBA(src, u, v+dy), linearRGBA(src, u, v-dy)
		e, f := linearRGBA(src, u+dx, v+dy), linearRGBA(src, u-dx, v-dy)
		g, h := linearRGBA(src, u+dx, v-dy), linearRGBA(src, u-dx, v+dy)
		for i := range 3 {
			rgb[i] += s * ((rgb[i]+a[i]+b[i]+c[i]+d[i]+e[i]+f[i]+g[i]+h[i])/9 - rgb[i])
		}
	case EffectVignette:
		dx, dy := u-.5, v-.5
		gain = 1 - s*min(1, 2*(dx*dx+dy*dy))
	case EffectLetterbox:
		if v < s*.125 || v >= 1-s*.125 {
			gain = 0
		}
	case EffectFlash:
		add = s * max(0, 1-float32(int(args[1])%15)/4)
		gain = 1 - add
	case EffectFringe:
		dx := 9 * s / float32(w)
		rgb[0], rgb[2] = linearRGBA(src, u+dx, v)[0], linearRGBA(src, u-dx, v)[2]
	case EffectGrain:
		hash := uint32(x)*67391 + uint32(y)*12289 + uint32(args[1])*52631
		hash = (hash ^ (hash >> 16)) * 73244475
		hash ^= hash >> 16
		add = (float32(hash&255)/255 - .5) * .28 * s
	case EffectWhite:
		gain, add = 1-s, s
	case EffectBlack:
		gain = 1 - s
	}
	for i := range 3 {
		rgb[i] = rgb[i]*gain + add
	}
	return rgb
}

//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"

	"onecut/internal/core/apptext"
)

const MaxVideoLayers = 8

type LayerParams [32]float32

const LayerRadius = 21

type VideoLayer struct {
	Image  *image.RGBA
	Params LayerParams
	Effect VideoEffect
	Cutout *LayerCutout
	Planes *VideoPlanes
	Grade  *GradeTable
}

func (l VideoLayer) size() image.Point {
	if l.Planes != nil {
		return l.Planes.Size
	}
	return l.Image.Rect.Size()
}

type LayerCutout struct {
	Bounds, Shape, Rotation, Key, Spill [4]float32
	Vertices                            [16][4]float32
	CPUImage                            func(*image.RGBA) *image.RGBA
}

type videoUpload struct {
	rgba *image.RGBA
	nv12 *VideoPlanes
}

type videoTexture struct {
	size             image.Point
	pixels           []byte
	stride, channels int
}

func (u videoUpload) textures() []videoTexture {
	if p := u.nv12; p != nil {
		n := p.Size.X * p.Size.Y
		return []videoTexture{
			{p.Size, p.Pixels[:n], p.Size.X, 1},
			{p.Size.Div(2), p.Pixels[n:], p.Size.X, 2},
		}
	}
	return []videoTexture{{u.rgba.Rect.Size(), u.rgba.Pix, u.rgba.Stride, 4}}
}

type EffectKind uint8

const (
	EffectBlur EffectKind = iota + 1
	EffectMosaic
	EffectVignette
	EffectLetterbox
	EffectFlash
	EffectShake
	EffectFringe
	EffectGrain
	EffectWhite
	EffectBlack
	EffectGaussianHorizontal
	EffectGaussianVertical
)

type VideoEffect struct {
	Kind     EffectKind
	Strength float32
	Frame    int
}

type videoPass struct {
	layers   []VideoLayer
	previous bool
	effect   VideoEffect
}

var fullFrame = LayerParams{.5, .5, 1, 1, 1, 1}

func videoPasses(layers []VideoLayer) ([]videoPass, error) {
	passes := make([]videoPass, 0, 1)
	appendLayers := func(batch []VideoLayer) {
		for len(batch) > 0 || len(passes) == 0 {
			previous := len(passes) > 0
			limit := MaxVideoLayers
			if previous {
				limit--
			}
			n := min(limit, len(batch))
			passes = append(passes, videoPass{layers: batch[:n], previous: previous})
			batch = batch[n:]
		}
	}
	start := 0
	for i, layer := range layers {
		if layer.Effect.Kind == 0 {
			continue
		}
		appendLayers(layers[start:i])
		passes = append(passes, videoPass{previous: true, effect: layer.Effect})
		start = i + 1
	}
	appendLayers(layers[start:])
	return passes, nil
}

func compose(c *CPUComposition, layers []VideoLayer, dst []byte) error {
	for i, layer := range layers {
		img := layer.Image
		if layer.Planes != nil {
			var err error
			img, err = layer.Planes.RGBA()
			if err != nil {
				return err
			}
		}
		if layer.Cutout != nil {
			img = layer.Cutout.CPUImage(img)
		}
		if err := c.layer(i, img, layer.Params, layer.Grade); err != nil {
			return err
		}
	}
	return c.Render(len(layers), dst)
}

func (c *CPUComposition) Compose(layers []VideoLayer, dst []byte) error {
	passes, err := videoPasses(layers)
	if err != nil {
		return err
	}
	if len(passes) == 1 {
		return compose(c, layers, dst)
	}
	size := image.Pt(c.width, c.height)
	if len(dst) != c.width*c.height*4 {
		return apptext.Error("无效的合成输出")
	}
	var previous *image.RGBA
	for i, pass := range passes {
		out := &image.RGBA{Rect: image.Rectangle{Max: size}, Stride: size.X * 4, Pix: dst}
		if i < len(passes)-1 {
			slot := i % len(c.scratch)
			if c.scratch[slot] == nil {
				c.scratch[slot] = image.NewRGBA(out.Rect)
			}
			out = c.scratch[slot]
		}
		if pass.effect.Kind != 0 {
			renderEffect(previous, out, pass.effect)
		} else {
			batch := pass.layers
			if pass.previous {
				batch = append([]VideoLayer{{Image: previous, Params: fullFrame}}, batch...)
			}
			if err := compose(c, batch, out.Pix); err != nil {
				return err
			}
		}
		previous = out
	}
	return nil
}

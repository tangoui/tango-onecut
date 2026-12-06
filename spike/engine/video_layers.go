//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"errors"
	"image"
)

const MaxVideoLayers = 8

type LayerParams [32]float32

type VideoLayer struct {
	Image  *image.RGBA
	Params LayerParams
	Effect VideoEffect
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

type layerCompositor interface {
	Layer(int, *image.RGBA, LayerParams) error
	Render(int, []byte) error
}

func compose(c layerCompositor, layers []VideoLayer, dst []byte) error {
	for i, layer := range layers {
		if err := c.Layer(i, layer.Image, layer.Params); err != nil {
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
		return errors.New("无效的合成输出")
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

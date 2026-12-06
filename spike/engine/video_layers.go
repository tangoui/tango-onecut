//go:build cgo && (darwin || windows || (linux && !android))

package engine

import "image"

const MaxVideoLayers = 7

type VideoLayer struct {
	Image  *image.RGBA
	Params LayerParams
}

func (c *Composition) Compose(layers []VideoLayer, dst []byte) error {
	for i, layer := range layers {
		if err := c.Layer(i, layer.Image, layer.Params); err != nil {
			return err
		}
	}
	return c.Render(len(layers), dst)
}

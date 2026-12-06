//go:build cgo && (windows || (linux && !android))

package engine

import (
	"image"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
)

type PreviewSurface struct{}

func NewPreviewSurface(*image.RGBA) *PreviewSurface { return nil }

func (*PreviewSurface) Texture(geom.Rect, uint64) paint.ExternalTexture {
	return paint.ExternalTexture{}
}

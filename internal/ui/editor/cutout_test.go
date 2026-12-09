//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"image/color"
	"testing"

	"onecut/internal/core/edit"
)

func TestMaskGeometryAndInversion(t *testing.T) {
	for _, kind := range []string{"linear", "mirror", "circle", "rectangle", "heart", "star"} {
		m := edit.DefaultMask(kind)
		m.Feather = 30
		g := maskGeometry(m, image.Rect(0, 0, 200, 100))
		if g.alpha(100, 52) < 128 || g.alpha(199, 0) > 128 {
			t.Errorf("%s: center=%d, corner=%d", kind, g.alpha(100, 52), g.alpha(199, 0))
		}
		m.Invert = true
		inverse := maskGeometry(m, image.Rect(0, 0, 200, 100))
		if a, b := g.alpha(114, 28), inverse.alpha(114, 28); int(a)+int(b) != 255 {
			t.Errorf("%s: mask=%d, inverse=%d", kind, a, b)
		}
	}
}

func TestChromaClassificationAndSpill(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 1))
	src.SetRGBA(0, 0, color.RGBA{G: 255, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 255, A: 255})
	src.SetRGBA(2, 0, color.RGBA{R: 120, G: 170, B: 40, A: 255})
	key := edit.Chroma{Enabled: true, Color: 0x00ff00, Strength: 45, Smooth: 20, Spill: 100}
	out := applyCutouts(src, src.Bounds(), edit.Mask{}, key)
	if got := out.RGBAAt(0, 0); got.A != 0 {
		t.Fatalf("green: %v", got)
	}
	if got := out.RGBAAt(1, 0); got != src.RGBAAt(1, 0) {
		t.Fatalf("red: %v", got)
	}
	if got := out.RGBAAt(2, 0); got.A != 255 || got.G >= 170 {
		t.Fatalf("spill: %v", got)
	}
}

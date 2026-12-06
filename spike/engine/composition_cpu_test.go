//go:build cgo && (windows || (linux && !android))

package engine

import (
	"image"
	"image/color"
	"testing"
)

func TestCompositionCopiesPremultipliedBaseAndBlendsClippedOverlay(t *testing.T) {
	canvas, err := OpenComposition(8, 6)
	if err != nil {
		t.Fatal(err)
	}
	defer canvas.Close()
	base := image.NewRGBA(image.Rect(0, 0, 12, 8)).SubImage(image.Rect(2, 1, 10, 7)).(*image.RGBA)
	for y := base.Rect.Min.Y; y < base.Rect.Max.Y; y++ {
		for x := base.Rect.Min.X; x < base.Rect.Max.X; x++ {
			base.SetRGBA(x, y, color.RGBA{R: 20, G: 10, A: 55})
		}
	}
	overlay := image.NewRGBA(image.Rect(0, 0, 1, 1))
	overlay.SetRGBA(0, 0, color.RGBA{R: 100, B: 40, A: 128})
	if err := canvas.Layer(0, base, LayerParams{.5, .5, 1, 1, 1, 1}); err != nil {
		t.Fatal(err)
	}
	if err := canvas.Layer(1, overlay, LayerParams{0, .5, .5, .5, .5, 1}); err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(image.Rect(0, 0, 8, 6))
	if err := canvas.Render(2, out.Pix); err != nil {
		t.Fatal(err)
	}
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			want := color.RGBA{R: 20, G: 10, A: 255}
			if x < 2 && y >= 1 && y < 4 {
				want = color.RGBA{R: 65, G: 7, B: 20, A: 255}
			}
			if got := out.RGBAAt(x, y); got != want {
				t.Errorf("pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
}

//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"
	"image/color"
	"testing"
)

func TestLookMatchesCPU(t *testing.T) {
	size := image.Pt(96, 54)
	img := image.NewRGBA(image.Rectangle{Max: size})
	for y := range size.Y {
		for x := range size.X {
			img.SetRGBA(x, y, color.RGBA{R: byte(x * 2), G: byte(y * 4), B: 180, A: 255})
		}
	}
	base := LayerParams{.5, .5, 1, 1, 1, 1}
	filter := base
	filter[14], filter[16], filter[20], filter[24], filter[28] = 1, .22, .2, .04, .3
	fg := base
	fg[4], fg[10], fg[12], fg[13], fg[31] = .4, 1, -.1339746, .5, 96.0/54
	layers := []VideoLayer{{Image: img, Params: filter}, {Image: img, Params: fg}}
	cpu, err := OpenCPUComposition(size.X, size.Y)
	if err != nil {
		t.Fatal(err)
	}
	defer cpu.Close()
	c, err := OpenComposition(size.X, size.Y)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	want := make([]byte, len(img.Pix))
	got := make([]byte, len(img.Pix))
	if err := cpu.Compose(layers, want); err != nil {
		t.Fatal(err)
	}
	if err := c.Compose(layers, got); err != nil {
		t.Fatal(err)
	}
	if offset := img.PixOffset(24, 0); want[offset] <= 50 {
		t.Fatalf("mirror then crop did not retain the right of source: %d", want[offset])
	}
	delta := 0
	for i, value := range got {
		delta = max(delta, int(value)-int(want[i]), int(want[i])-int(value))
	}
	if delta > 2 {
		t.Fatalf("maximum channel error %d", delta)
	}
	t.Logf("maximum channel error %d", delta)
}

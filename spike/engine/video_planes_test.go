//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"image"
	"testing"
)

func TestNV12BT709(t *testing.T) {
	for _, tc := range []struct {
		name string
		full bool
		y    []byte
		uv   []byte
	}{
		{"limited", false, []byte{16, 235, 63, 173}, []byte{102, 240, 42, 26}},
		{"full", true, []byte{0, 255, 54, 182}, []byte{99, 255, 30, 12}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &VideoPlanes{
				Size: image.Pt(8, 2), FullRange: tc.full,
				Pixels: append([]byte{tc.y[0], tc.y[0], tc.y[1], tc.y[1], tc.y[2], tc.y[2], tc.y[3], tc.y[3],
					tc.y[0], tc.y[0], tc.y[1], tc.y[1], tc.y[2], tc.y[2], tc.y[3], tc.y[3],
					128, 128, 128, 128}, tc.uv...),
			}
			pic, err := p.RGBA()
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range [][3]byte{{0, 0, 0}, {255, 255, 255}, {255, 0, 0}, {0, 255, 0}} {
				got := pic.RGBAAt(i*2, 0)
				for c, value := range []byte{got.R, got.G, got.B} {
					if int(max(value, want[c])-min(value, want[c])) > 4 {
						t.Fatalf("bar %d channel %d = %d, want %d", i, c, value, want[c])
					}
				}
				if got.A != 255 {
					t.Fatalf("bar %d alpha %d", i, got.A)
				}
			}
		})
	}
}

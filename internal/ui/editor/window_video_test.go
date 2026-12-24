//go:build cgo && (windows || (linux && !android))

package editor

import (
	"image"
	"image/color"
	"os"
	"strings"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func TestWindowVideoNV12(t *testing.T) {
	if os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") != "1" || readGPUPreview == nil {
		t.Skip("requires the native GPU test driver")
	}
	for _, full := range []bool{false, true} {
		name, black, white := "limited", byte(16), byte(235)
		if full {
			name, black, white = "full", 0, 255
		}
		t.Run(name, func(t *testing.T) {
			const w, h = 64, 32
			data := make([]byte, w*h*3/2)
			for i := range w * h {
				data[i] = black
				if i%w >= w/2 {
					data[i] = white
				}
			}
			for i := w * h; i < len(data); i++ {
				data[i] = 128
			}
			for y := range h / 2 {
				for x := w / 4; x < w/2; x += 2 {
					data[w*h+y*w+x] = 117
					data[w*h+y*w+x+1] = 135
				}
			}
			planes := &engine.VideoPlanes{Size: image.Pt(w, h), Pixels: data, FullRange: full}
			want, err := planes.RGBA()
			if err != nil {
				t.Fatal(err)
			}
			var backend string
			win := engine.NewWindowPreview(func(value string) { backend = value })
			surface := win.Surface(planes.Size, []engine.VideoLayer{{Planes: planes, Params: engine.LayerParams{.5, .5, 1, 1, 1, 1}}}, func() *image.RGBA { return want })
			page := func(c *ui.Context) {
				ui.Div(c, layout.W(w), layout.H(h)).Paint(func(l *paint.List, _ geom.Rect) {
					l.External(surface.Texture(geom.R(0, 0, w, h), 1))
				})
			}
			d, _, closeDriver, renderer, err := newDrawDriver(page, ui.DriverOptions{Width: w, Height: h})
			if err != nil {
				t.Fatal(err)
			}
			defer closeDriver()
			d.Frame()
			if backend == "" || strings.HasPrefix(backend, "CPU") {
				t.Fatalf("compositor path %q, renderer %s", backend, renderer)
			}
			got, err := readGPUPreview()
			if err != nil {
				t.Fatal(err)
			}
			delta := channelDelta(got, want)
			t.Logf("%s NV12 vs libswscale RGBA: maximum error %d", backend, delta)
			if delta > 3 {
				t.Fatalf("maximum error %d exceeds 3 levels", delta)
			}
		})
	}
}

func TestWindowVideoCompositionParity(t *testing.T) {
	if os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") != "1" || readGPUPreview == nil {
		t.Skip("requires the native GPU test driver")
	}
	project := edit.New("window video parity")
	project.Lanes = 4
	project.Items = []edit.Item{
		{ID: 1, Asset: 1, Duration: 60},
		{ID: 2, Asset: 2, Track: 1, Duration: 60, Style: edit.Style{
			Scale: 69, X: -12, Y: 21, Opacity: 72, Saturation: 64, Light: -10, Filter: "warm",
		}},
		{ID: 3, Track: 2, Duration: 60, Kind: edit.StickerItem, Text: "heart"},
		{ID: 4, Track: 3, Duration: 60, Kind: edit.TextItem, Text: "GPU"},
	}
	project.Captions = []edit.Caption{{Start: 0, End: 30, Text: "Caption"}}
	var r sceneRenderer
	defer r.close()
	w, h := project.Ratio.Dimensions(1080)
	fetch := func(item edit.Item, _ int) (picture, error) {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				a := uint8(255)
				if item.ID == 2 {
					a = uint8(min(255, max(0, (x-w/5)/3)))
				}
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(int(a) * ((x + y) % 181) / 255),
					G: uint8(int(a) * (y % 173) / 255),
					B: uint8(int(a) * (x % 191) / 255), A: a,
				})
			}
		}
		return picture{img: img, pts: 20}, nil
	}
	scene, err := r.prepare(project, 20, 1080, fetch)
	if err != nil {
		t.Fatal(err)
	}
	want, err := scene.compose(&r)
	if err != nil {
		t.Fatal(err)
	}
	var backend string
	win := engine.NewWindowPreview(func(value string) { backend = value })
	surface := win.Surface(scene.size, scene.layers, func() *image.RGBA { return want })
	sequence := ui.NewSignal(uint64(1))
	page := func(c *ui.Context) {
		generation := sequence.Get(c)
		ui.Div(c, layout.W(float32(w)), layout.H(float32(h))).Paint(func(l *paint.List, _ geom.Rect) {
			l.External(surface.Texture(geom.R(0, 0, float32(w), float32(h)), generation))
		})
	}
	d, _, closeDriver, name, err := newDrawDriver(page, ui.DriverOptions{Width: float32(w), Height: float32(h)})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	d.Frame()
	if backend == "" || strings.HasPrefix(backend, "CPU") {
		t.Fatalf("compositor path %q, renderer %s", backend, name)
	}
	got, err := readGPUPreview()
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("readback dimensions %s, want %s", got.Bounds(), want.Bounds())
	}
	var maxError int
	for i, x := range got.Pix {
		y := want.Pix[i]
		maxError = max(maxError, int(max(x, y)-min(x, y)))
	}
	t.Logf("%s %dx%d, %d scene layers, maximum absolute per-channel error %d", backend, w, h, len(scene.layers), maxError)
	if maxError > 2 {
		t.Fatalf("maximum error %d exceeds 2 levels of 8-bit rounding", maxError)
	}
	scene.layers = append(scene.layers,
		engine.VideoLayer{Effect: engine.VideoEffect{Kind: engine.EffectFringe, Strength: .65, Frame: 20}},
		engine.VideoLayer{Effect: engine.VideoEffect{Kind: engine.EffectGrain, Strength: .65, Frame: 20}},
	)
	want, err = scene.compose(&r)
	if err != nil {
		t.Fatal(err)
	}
	surface = win.Surface(scene.size, scene.layers, func() *image.RGBA { return want })
	sequence.Update(func(n uint64) uint64 { return n + 1 })
	d.Frame()
	got, err = readGPUPreview()
	if err != nil {
		t.Fatal(err)
	}
	maxError = channelDelta(got, want)
	t.Logf("%s with chromatic fringe and grain, maximum absolute per-channel error %d", backend, maxError)
	if maxError > 3 {
		t.Fatalf("maximum error %d exceeds 3 levels for the two effects", maxError)
	}
}

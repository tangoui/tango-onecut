//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func checkPerformancePixels(t *testing.T, project edit.Project, dir string, effects bool) {
	t.Helper()
	frame := 60
	if effects {
		frame = 140
	}
	rgba := previewPool{readers: make(map[int]*Preview)}
	defer closePixelPool(&rgba)
	scene, err := rgba.prepare(project, frame, 1080)
	if err != nil {
		t.Fatal(err)
	}
	w, h := scene.size.X, scene.size.Y
	cpu, err := engine.OpenCPUComposition(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer cpu.Close()
	want := image.NewRGBA(image.Rectangle{Max: scene.size})
	if err := cpu.Compose(scene.layers, want.Pix); err != nil {
		t.Fatal(err)
	}
	var got *image.RGBA
	var backend string
	if engine.UsesMetalComposition {
		got, err = scene.compose(&rgba.renderer)
		backend = "Metal"
	} else {
		if readGPUPreview == nil {
			t.Fatal("requires an offscreen native GPU test driver")
		}
		win := engine.NewWindowPreview(func(path string) { backend = path })
		native := previewPool{readers: make(map[int]*Preview), planar: runtime.GOOS == "windows"}
		defer closePixelPool(&native)
		nativeScene, err := native.prepare(project, frame, 1080)
		if err != nil {
			t.Fatal(err)
		}
		surface := win.Surface(scene.size, nativeScene.layers, func() *image.RGBA { return want })
		d, _, closeDriver, name, err := newDrawDriver(func(c *ui.Context) {
			ui.Div(c, layout.W(float32(w)), layout.H(float32(h))).Paint(func(l *paint.List, r geom.Rect) {
				l.External(surface.Texture(r, 1))
			})
		}, ui.DriverOptions{Width: float32(w), Height: float32(h)})
		if err != nil {
			t.Fatal(err)
		}
		defer closeDriver()
		d.Frame()
		if backend == "" || strings.HasPrefix(backend, "CPU") {
			t.Fatalf("compositor path %q, renderer %s", backend, name)
		}
		got, err = readGPUPreview()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if got.Rect != want.Rect {
		t.Fatalf("readback dimensions %v, want %v", got.Rect, want.Rect)
	}
	t.Logf("%s frame %d 1080p, %d layers, maximum per-channel GPU/CPU error %d",
		backend, frame, len(scene.layers), channelDelta(got, want))
	savePNG(t, filepath.Join(dir, "rgba-cpu.png"), want)
	savePNG(t, filepath.Join(dir, "rgba-gpu.png"), got)
}

func closePixelPool(pool *previewPool) {
	for _, reader := range pool.readers {
		reader.close()
	}
	pool.renderer.close()
}

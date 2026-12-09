//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"os"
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

func phase10Cube(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "channel-swap.cube")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "LUT_3D_SIZE 17")
	for z := range 17 {
		for y := range 17 {
			for x := range 17 {
				fmt.Fprintf(w, "%f %f %f\n", float64(z)/16, float64(y)/16, float64(x)/16)
			}
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func phase10Grades(lut string) map[string]edit.Grade {
	hsl := edit.Grade{}
	hsl.HSL[0] = [3]int{36, -23, 10}
	hsl.HSL[4] = [3]int{-20, 28, -7}
	curves := edit.Grade{}
	curves.Curves[0][2] = edit.CurvePoint{X: 470, Y: 585}
	curves.Curves[1][1] = edit.CurvePoint{X: 235, Y: 290}
	curves.Curves[2][1] = edit.CurvePoint{X: 260, Y: 210}
	curves.Curves[3][3] = edit.CurvePoint{X: 740, Y: 630}
	return map[string]edit.Grade{
		"hsl": hsl, "curves": curves, "lut": {LUT: lut, Strength: 100},
		"combined": {HSL: hsl.HSL, Curves: curves.Curves, LUT: lut, Strength: 76},
	}
}

func TestPhase10GradePixels(t *testing.T) {
	if runtime.GOOS != "darwin" && (os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") != "1" || readGPUPreview == nil) {
		t.Skip("requires the native GPU test driver")
	}
	const short = 180
	p := edit.New("grade pixels")
	w, h := p.Ratio.Dimensions(short)
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			src.SetRGBA(x, y, color.RGBA{R: byte(x * 13), G: byte(y * 9), B: byte(x*17 + y*3), A: 255})
		}
	}
	for _, name := range []string{"hsl", "curves", "lut", "combined"} {
		grades := phase10Grades(phase10Cube(t))
		t.Run(name, func(t *testing.T) {
			p.Items = []edit.Item{{ID: 1, Asset: 1, Duration: 30, Grade: grades[name]}}
			var r sceneRenderer
			defer r.close()
			scene, err := r.prepare(p, 0, short, func(edit.Item, int) (picture, error) { return picture{img: src}, nil })
			if err != nil {
				t.Fatal(err)
			}
			cpu, err := engine.OpenCPUComposition(w, h)
			if err != nil {
				t.Fatal(err)
			}
			defer cpu.Close()
			want := image.NewRGBA(src.Rect)
			if err := cpu.Compose(scene.layers, want.Pix); err != nil {
				t.Fatal(err)
			}
			if channelDelta(want, src) < 10 {
				t.Fatal("grade did not affect the source image")
			}
			var got *image.RGBA
			backend := "Metal"
			if engine.UsesMetalComposition {
				gpu, openErr := engine.OpenComposition(w, h)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer gpu.Close()
				got = image.NewRGBA(src.Rect)
				err = gpu.Compose(scene.layers, got.Pix)
			} else {
				win := engine.NewWindowPreview(func(path string) { backend = path })
				surface := win.Surface(scene.size, scene.layers, func() *image.RGBA { return want })
				d, _, closeDriver, _, openErr := newDrawDriver(func(c *ui.Context) {
					ui.Div(c, layout.W(float32(w)), layout.H(float32(h))).Paint(func(l *paint.List, r geom.Rect) {
						l.External(surface.Texture(r, 1))
					})
				}, ui.DriverOptions{Width: float32(w), Height: float32(h)})
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer closeDriver()
				d.Frame()
				if backend == "Metal" || strings.HasPrefix(backend, "CPU") {
					t.Fatalf("native renderer unavailable: %s", backend)
				}
				got, err = readGPUPreview()
			}
			if err != nil {
				t.Fatal(err)
			}
			delta := channelDelta(want, got)
			t.Logf("%s/CPU maximum 8-bit channel error %d", backend, delta)
			if delta > 3 {
				t.Fail()
			}
			if dir := os.Getenv("YIJIAN_PHASE10_OUTPUT"); dir != "" {
				savePNG(t, filepath.Join(dir, name+"-cpu.png"), want)
				savePNG(t, filepath.Join(dir, name+"-gpu.png"), got)
			}
		})
	}
}

func TestPhase10GradeExport(t *testing.T) {
	src, out := os.Getenv("YIJIAN_PHASE10_SOURCE"), os.Getenv("YIJIAN_PHASE10_OUTPUT")
	if src == "" || out == "" {
		t.Skip("set a 1080p color and audio fixture and output directory")
	}
	grades := phase10Grades(phase10Cube(t))
	grades["baseline"] = edit.Grade{}
	for _, name := range []string{"baseline", "hsl", "curves", "lut", "combined"} {
		t.Run(name, func(t *testing.T) {
			h := edit.NewHistory(edit.New(name))
			if err := h.Import(src, 30); err != nil {
				t.Fatal(err)
			}
			id := h.Project().Items[0].ID
			if grade := grades[name]; grade != (edit.Grade{}) && !h.SetGrade(id, grade) {
				t.Fatal("grade was rejected")
			}
			if name == "combined" {
				style := h.Project().Items[0].Appearance()
				style.FadeIn, style.FadeOut = 8, 9
				if !h.Style(id, style, "") || !h.SetDenoise(id, 70) || !h.SetKeyframe(id, edit.KeyLUTStrength, 0, 25, edit.Linear) ||
					!h.SetKeyframe(id, edit.KeyLUTStrength, 29, 100, edit.Linear) {
					t.Fatal("set fade, noise and keyframes")
				}
			}
			p := h.Project()
			pool := previewPool{readers: make(map[int]*Preview)}
			defer closePixelPool(&pool)
			options := defaultExportOptions()
			options.Short = 480
			frames, peak, gpuPeak := 0, 0, -1
			err := exportWithOptions(t.Context(), p, filepath.Join(out, name+".mp4"), options, nil, func(frame int, encoderInput *image.RGBA) {
				preview, err := pool.frame(p, frame, options.shortSide())
				if err != nil {
					t.Fatal(err)
				}
				peak = max(peak, channelDelta(preview.img, encoderInput))
				if frame == 10 {
					savePNG(t, filepath.Join(out, name+"-preencode.png"), encoderInput)
					if runtime.GOOS != "darwin" && readGPUPreview != nil && os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") == "1" {
						scene, err := pool.prepare(p, frame, options.shortSide())
						if err != nil {
							t.Fatal(err)
						}
						gpu := phase10DesktopFrame(t, scene, preview.img)
						gpuPeak = channelDelta(gpu, encoderInput)
						savePNG(t, filepath.Join(out, name+"-native-preview.png"), gpu)
					}
				}
				frames++
			})
			if err != nil || frames != 30 || peak != 0 {
				t.Fatalf("frames=%d, preview/encoder maximum error=%d, error=%v", frames, peak, err)
			}
			t.Logf("frames=%d, preview/encoder maximum error=%d", frames, peak)
			if gpuPeak >= 0 {
				t.Logf("native desktop preview/encoder frame 10 maximum error=%d", gpuPeak)
				if gpuPeak > 3 {
					t.Fail()
				}
			}
		})
	}
}

func phase10DesktopFrame(t *testing.T, scene preparedScene, fallback *image.RGBA) *image.RGBA {
	t.Helper()
	var backend string
	win := engine.NewWindowPreview(func(path string) { backend = path })
	surface := win.Surface(scene.size, scene.layers, func() *image.RGBA { return fallback })
	w, h := float32(scene.size.X), float32(scene.size.Y)
	d, _, closeDriver, _, err := newDrawDriver(func(c *ui.Context) {
		ui.Div(c, layout.W(w), layout.H(h)).Paint(func(l *paint.List, r geom.Rect) {
			l.External(surface.Texture(r, 1))
		})
	}, ui.DriverOptions{Width: w, Height: h})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	d.Frame()
	if backend == "" || strings.HasPrefix(backend, "CPU") {
		t.Fatalf("native renderer unavailable: %s", backend)
	}
	got, err := readGPUPreview()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

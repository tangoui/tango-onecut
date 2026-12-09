//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func TestCanvasFitAndFill(t *testing.T) {
	for _, tc := range []struct {
		source, canvas image.Point
		fitX, fitY     float32
		fillX, fillY   float32
	}{
		{image.Pt(160, 90), image.Pt(90, 160), 1, 81.0 / 256, 256.0 / 81, 1},
		{image.Pt(100, 100), image.Pt(160, 90), 9.0 / 16, 1, 1, 16.0 / 9},
		{image.Pt(90, 120), image.Pt(90, 120), 1, 1, 1, 1},
	} {
		x, y := fitCanvas(tc.source, tc.canvas, false)
		a, b := fitCanvas(tc.source, tc.canvas, true)
		if x != tc.fitX || y != tc.fitY || a != tc.fillX || b != tc.fillY {
			t.Errorf("%v in %v: got fit %v %v and fill %v %v", tc.source, tc.canvas, x, y, a, b)
		}
	}
}

func TestPhase11CanvasPixels(t *testing.T) {
	const short = 180
	p := edit.New("canvas")
	p.Ratio = edit.Tall
	src := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range src.Rect.Dy() {
		for x := range src.Rect.Dx() {
			src.SetRGBA(x, y, color.RGBA{R: byte(x*2 + y), G: byte(y * 5), B: byte(x + 3*y), A: 255})
		}
	}
	for _, mode := range []string{edit.BackgroundColor, edit.BackgroundBlur, "round"} {
		t.Run(mode, func(t *testing.T) {
			item := edit.Item{ID: 1, Asset: 1, Duration: 30, Style: edit.Style{Scale: 100, Opacity: 100, Saturation: 100, Gain: 100}}
			switch mode {
			case edit.BackgroundColor:
				item.Background = edit.CanvasBackground{Mode: mode, Color: 0x24387c}
			case edit.BackgroundBlur:
				item.Background = edit.CanvasBackground{Mode: mode, Blur: 75}
			default:
				item.Style.Radius = 100
			}
			p.Items = []edit.Item{item}
			var r sceneRenderer
			defer r.close()
			scene, err := r.prepare(p, 0, short, func(edit.Item, int) (picture, error) { return picture{img: src}, nil })
			if err != nil {
				t.Fatal(err)
			}
			cpu, err := engine.OpenCPUComposition(scene.size.X, scene.size.Y)
			if err != nil {
				t.Fatal(err)
			}
			defer cpu.Close()
			img := image.NewRGBA(image.Rectangle{Max: scene.size})
			if err := cpu.Compose(scene.layers, img.Pix); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case edit.BackgroundColor:
				if c := img.RGBAAt(0, 0); c != (color.RGBA{0x24, 0x38, 0x7c, 255}) {
					t.Fatalf("background corner is %v", c)
				}
			case edit.BackgroundBlur:
				if c := img.RGBAAt(0, 0); c == (color.RGBA{A: 255}) {
					t.Fatal("blur background did not fill the canvas")
				}
			default:
				corner := img.RGBAAt(0, (scene.size.Y-101)/2+1)
				inside := img.RGBAAt(scene.size.X/2, (scene.size.Y-101)/2+2)
				if corner != (color.RGBA{A: 255}) || inside == (color.RGBA{A: 255}) {
					t.Fatalf("corner=%v, inside=%v", corner, inside)
				}
			}
			var native *image.RGBA
			switch {
			case runtime.GOOS == "darwin":
				gpu, err := engine.OpenComposition(scene.size.X, scene.size.Y)
				if err != nil {
					t.Fatal(err)
				}
				defer gpu.Close()
				native = image.NewRGBA(img.Bounds())
				if err := gpu.Compose(scene.layers, native.Pix); err != nil {
					t.Fatal(err)
				}
			case readGPUPreview != nil && os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") == "1":
				native = phase10DesktopFrame(t, scene, img)
			}
			if native != nil {
				delta := channelDelta(img, native)
				t.Logf("CPU vs native max RGBA8 channel error: %d", delta)
				if delta > 4 {
					t.Errorf("CPU vs native channel difference %d", delta)
				}
			}
			if dir := os.Getenv("YIJIAN_PHASE11_OUTPUT"); dir != "" {
				savePNG(t, filepath.Join(dir, mode+"-cpu.png"), img)
				if native != nil {
					savePNG(t, filepath.Join(dir, mode+"-native.png"), native)
				}
			}
		})
	}
}

func TestCanvasAppearanceUsesContentOfPaddedDecode(t *testing.T) {
	const short = 180
	p := edit.New("padded decode")
	p.Ratio = edit.Tall
	w, h := exportDimensions(p.Ratio, short)
	padding := (h - 100) / 2
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := padding; y < padding+100; y++ {
		for x := range w {
			src.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	item := edit.Item{ID: 1, Asset: 1, Duration: 30, Background: edit.CanvasBackground{Mode: edit.BackgroundColor, Color: 0x123456}}
	item.Style = item.Appearance()
	item.Style.Radius = 100
	p.Items = []edit.Item{item}
	var r sceneRenderer
	defer r.close()
	got, err := r.frame(p, 0, short, func(edit.Item, int) (picture, error) { return picture{img: src}, nil })
	if err != nil {
		t.Fatal(err)
	}
	bg := color.RGBA{0x12, 0x34, 0x56, 255}
	if out, corner, middle := got.img.RGBAAt(15, 10), got.img.RGBAAt(1, padding+1), got.img.RGBAAt(w/2, h/2); out != bg || corner != bg || middle != (color.RGBA{R: 255, A: 255}) {
		t.Fatalf("background=%v, rounded corner=%v, foreground=%v", out, corner, middle)
	}
}

func TestPhase11Export(t *testing.T) {
	src, out := os.Getenv("YIJIAN_PHASE11_SOURCE"), os.Getenv("YIJIAN_PHASE11_OUTPUT")
	if src == "" || out == "" {
		t.Skip("requires the phase 11 video and output directory")
	}
	opts := defaultExportOptions()
	opts.Short = 480
	h := edit.NewHistory(edit.New("portrait cover"))
	if err := h.Import(src, 24); err != nil {
		t.Fatal(err)
	}
	id := h.Project().Items[0].ID
	if !h.SetRatio(edit.Tall) || !h.SetBackground(id, edit.CanvasBackground{Mode: edit.BackgroundBlur, Blur: 75}, false) ||
		!h.SetKeyframe(id, edit.KeyRadius, 0, 60, edit.Linear) || !h.SetKeyframe(id, edit.KeyRadius, 20, 100, edit.Linear) ||
		!h.SetCover(edit.Cover{Kind: edit.CoverFrame, Frame: 9}) {
		t.Fatal("test scene setup failed")
	}
	p := h.Project()
	path := filepath.Join(out, "appearance.mp4")
	pool := previewPool{readers: make(map[int]*Preview)}
	defer closePixelPool(&pool)
	w, height := exportDimensions(p.Ratio, opts.shortSide())
	reader, err := newPreviewSize(src, w, height)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.close()
	target := engine.TargetUS(9)
	padded, err := reader.readFitted(target, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	fitted, err := reader.readFitted(target, true, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if fitted.img.Rect == padded.img.Rect || fitted.pts != padded.pts ||
		!bytes.Equal(fitted.img.Pix, canvasContent(padded.img).Pix) {
		t.Fatalf("tight decode differs from visible content: %v at %d, padded %v at %d",
			fitted.img.Rect, fitted.pts, padded.img.Rect, padded.pts)
	}
	frames, peak := 0, 0
	var expectedCover []byte
	err = exportWithOptions(t.Context(), p, path, opts, nil, func(frame int, encoderInput *image.RGBA) {
		preview, err := pool.frame(p, frame, opts.shortSide())
		if err != nil {
			t.Fatal(err)
		}
		peak = max(peak, channelDelta(preview.img, encoderInput))
		frames++
		if frame == p.Cover.Frame {
			var bright int
			for x := 0; x < encoderInput.Bounds().Dx(); x += 8 {
				pixel := encoderInput.RGBAAt(x, encoderInput.Bounds().Dy()/8)
				if max(pixel.R, pixel.G, pixel.B) > 24 {
					bright++
				}
			}
			if bright < 10 {
				t.Error("decoded source did not fill the letterbox with the blur background")
			}
			var encoded bytes.Buffer
			if err := jpeg.Encode(&encoded, encoderInput, &jpeg.Options{Quality: 90}); err != nil {
				t.Fatal(err)
			}
			expectedCover = encoded.Bytes()
			savePNG(t, filepath.Join(out, "appearance-preencode.png"), encoderInput)
			if readGPUPreview != nil && os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") == "1" && runtime.GOOS != "darwin" {
				scene, err := pool.prepare(p, frame, opts.shortSide())
				if err != nil {
					t.Fatal(err)
				}
				gpu := phase10DesktopFrame(t, scene, preview.img)
				delta := channelDelta(gpu, encoderInput)
				savePNG(t, filepath.Join(out, "appearance-native-preview.png"), gpu)
				t.Logf("desktop native preview/pre-encode max channel error: %d", delta)
				if delta > 4 {
					t.Fail()
				}
			}
		}
	})
	if err != nil || frames != 24 || peak != 0 {
		t.Fatalf("export = %v, frames=%d, max preview/pre-encode channel error=%d", err, frames, peak)
	}
	actualCover, err := os.ReadFile(filepath.Join(out, "appearance.jpg"))
	if err != nil || !bytes.Equal(actualCover, expectedCover) {
		t.Fatalf("cover file differs from frame 9: %v", err)
	}
	t.Logf("frames=%d, max preview/pre-encode channel error=%d, cover frame=%d", frames, peak, p.Cover.Frame)
}

func TestCoverPublicationRollsBackOnVideoCollision(t *testing.T) {
	dir := t.TempDir()
	video, cover, tmpvideo, tmpcover := filepath.Join(dir, "out.mp4"), filepath.Join(dir, "out.jpg"), filepath.Join(dir, "pending.mp4"), filepath.Join(dir, "pending.jpg")
	for _, path := range []string{video, tmpvideo, tmpcover} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := publishCover(tmpvideo, video, tmpcover, cover); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected a destination collision, got %v", err)
	}
	if _, err := os.Stat(cover); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphaned JPEG: %v", err)
	}
}

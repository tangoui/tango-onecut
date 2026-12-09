//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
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

func TestStyledTextRasters(t *testing.T) {
	if err := registerTextFonts(); err != nil {
		t.Fatal(err)
	}
	style := edit.DefaultTextStyle(0)
	style.Font = edit.BundledSans
	base := renderText("中文 Aa", style, 360, 640, 360, 1, 1)
	for _, variant := range []struct {
		name   string
		change func(*edit.TextStyle)
	}{
		{"fill", func(s *edit.TextStyle) { s.Fill = 0xffdd2200 }},
		{"outline", func(s *edit.TextStyle) { s.StrokeWidth = 16 }},
		{"shadow", func(s *edit.TextStyle) { s.Shadow, s.ShadowX, s.ShadowBlur = 0xff00ff00, 12, 8 }},
		{"background", func(s *edit.TextStyle) { s.Background, s.Padding, s.Corner = 0xff0088cc, 12, 8 }},
		{"gradient", func(s *edit.TextStyle) { s.Gradient = 0xff00ff00 }},
		{"italic", func(s *edit.TextStyle) { s.Italic = true }},
		{"underline", func(s *edit.TextStyle) { s.Underline = true }},
	} {
		t.Run(variant.name, func(t *testing.T) {
			next := style
			variant.change(&next)
			got := renderText("中文 Aa", next, 360, 640, 360, 1, 1)
			if got == nil || channelDelta(base, got) == 0 {
				t.Fatal("style did not change the raster")
			}
		})
	}
	for _, fraction := range []float64{0, .2, .7} {
		for _, fractions := range [][2]float64{{fraction, 1}, {1, fraction}} {
			got := renderText("中文 Aa", style, 360, 640, 360, fractions[0], fractions[1])
			if got == nil || got.Rect != base.Rect || channelDelta(base, got) == 0 {
				t.Fatalf("bad letter animation at %v", fractions)
			}
		}
	}
	for _, stickerID := range edit.Stickers {
		got := sticker(stickerID.ID, 48, rgb(0xefb730))
		if got == nil || got.RGBAAt(24, 24).A == 0 && bytes.Equal(got.Pix, make([]byte, len(got.Pix))) {
			t.Fatalf("empty sticker %s", stickerID.ID)
		}
	}
}

func TestTextGPUComposition(t *testing.T) {
	if runtime.GOOS != "darwin" && (os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") != "1" || readGPUPreview == nil) {
		t.Skip("requires the GPU diagnostic driver")
	}
	const short = 180
	p := edit.New("text pixels")
	w, h := p.Ratio.Dimensions(short)
	p.Lanes = 2
	p.Items = []edit.Item{{ID: 1, Asset: 1, Duration: 120}, {ID: 2, Kind: edit.TextItem, Track: 1, Duration: 120, Text: "花字 AaBb"}}
	p.Assets = []edit.Asset{{ID: 1, Frames: 120}}
	background := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			background.SetRGBA(x, y, color.RGBA{R: uint8(x / 2), G: uint8(y), B: 40, A: 255})
		}
	}
	renderer := &sceneRenderer{}
	defer renderer.close()
	cpu, err := engine.OpenCPUComposition(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer cpu.Close()
	var verify func(preparedScene, *image.RGBA) (*image.RGBA, error)
	backend := "Metal"
	if runtime.GOOS == "darwin" {
		gpu, err := engine.OpenComposition(w, h)
		if err != nil {
			t.Fatal(err)
		}
		defer gpu.Close()
		verify = func(scene preparedScene, _ *image.RGBA) (*image.RGBA, error) {
			got := image.NewRGBA(background.Rect)
			return got, gpu.Compose(scene.layers, got.Pix)
		}
	} else {
		backend = ""
		win := engine.NewWindowPreview(func(name string) { backend = name })
		var surf *engine.PreviewSurface
		var seq uint64
		d, _, closeDriver, _, err := newDrawDriver(func(c *ui.Context) {
			ui.Div(c, layout.W(float32(w)), layout.H(float32(h))).Paint(func(l *paint.List, r geom.Rect) {
				l.External(surf.Texture(r, seq))
			})
		}, ui.DriverOptions{Width: float32(w), Height: float32(h)})
		if err != nil {
			t.Fatal(err)
		}
		defer closeDriver()
		verify = func(scene preparedScene, reference *image.RGBA) (*image.RGBA, error) {
			seq++
			surf = win.Surface(scene.size, scene.layers, func() *image.RGBA { return reference })
			d.Frame()
			if backend == "" || strings.HasPrefix(backend, "CPU") {
				return nil, fmt.Errorf("unexpected GPU path %q", backend)
			}
			return readGPUPreview()
		}
	}
	check := func(name string, frame int) {
		t.Run(name, func(t *testing.T) {
			scene, err := renderer.prepare(p, frame, short, func(edit.Item, int) (picture, error) {
				return picture{img: background}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			reference := image.NewRGBA(background.Rect)
			if err := cpu.Compose(scene.layers, reference.Pix); err != nil {
				t.Fatal(err)
			}
			got, err := verify(scene, reference)
			if err != nil {
				t.Fatal(err)
			}
			delta := channelDelta(reference, got)
			t.Logf("%s maximum RGBA error %d", backend, delta)
			if delta > 4 {
				t.Fatalf("render error %d exceeds tolerance", delta)
			}
		})
	}
	styles := []struct {
		name string
		fn   func(*edit.TextStyle)
	}{
		{"outline", func(s *edit.TextStyle) { s.StrokeWidth = 9 }},
		{"shadow", func(s *edit.TextStyle) { s.Shadow, s.ShadowY, s.ShadowBlur = 0xff21aacc, 9, 22 }},
		{"background", func(s *edit.TextStyle) { s.Background, s.Corner, s.Padding = 0xd0955300, 35, 15 }},
		{"gradient", func(s *edit.TextStyle) { s.Gradient = 0xffa629f3 }},
	}
	for _, item := range styles {
		style := edit.DefaultTextStyle(0)
		style.Font = edit.BundledSans
		item.fn(&style)
		p.Items[1].Type = style
		check(item.name, 20)
	}
	for _, anim := range edit.TextAnimations[1:] {
		for _, phase := range []string{"in", "out", "loop"} {
			a := edit.Animation{Kind: anim.ID, Frames: 30}
			frame := 9
			switch phase {
			case "in":
				p.Items[1].Look = edit.Look{In: a}
			case "out":
				p.Items[1].Look = edit.Look{Out: a}
				frame = 110
			case "loop":
				p.Items[1].Look = edit.Look{Loop: a}
			}
			check(phase+"-"+anim.ID, frame)
		}
	}
	p.Captions = []edit.Caption{{Start: 0, End: 120, Text: "样式字幕", Style: edit.CaptionStyle{Text: edit.WordArt[4].Style, Y: 32}}}
	check("caption-override", 23)
}

func TestStyledSampleReadback(t *testing.T) {
	dir := os.Getenv("YIJIAN_TEXT_REPORT")
	if dir == "" {
		t.Skip("set YIJIAN_TEXT_REPORT to run the full export sample")
	}
	p := edit.New("花字与贴纸")
	p.Lanes = 3
	add := func(i edit.Item) {
		i.ID = p.NextID
		p.NextID++
		p.Items = append(p.Items, i)
	}
	presets := append(append([]edit.TextPreset(nil), edit.WordArt...), edit.TextTemplates...)
	for i, preset := range presets {
		anim := edit.TextAnimations[1+i%(len(edit.TextAnimations)-1)].ID
		add(edit.Item{Track: 1, Start: 12 * i, Duration: 12, Kind: edit.TextItem, Text: preset.Text, Type: preset.Style,
			Style: edit.Style{Scale: 90, Opacity: 100, Gain: 100, Saturation: 100, X: -16, Y: -14},
			Look: edit.Look{In: edit.Animation{Kind: anim, Frames: 5}, Loop: edit.Animation{Kind: "swing", Frames: 12},
				Out: edit.Animation{Kind: "fade", Frames: 4}}})
	}
	for i, stickerID := range edit.Stickers {
		add(edit.Item{Track: 2, Start: i * 7, Duration: 7, Kind: edit.StickerItem, Text: stickerID.ID,
			Style: edit.Style{Scale: 100, Opacity: 100, Gain: 100, Saturation: 100, Color: 0xf4b740, X: 25, Y: 15},
			Look:  edit.Look{Rotation: 11, FlipX: i%2 == 0}})
	}
	for i, ext := range []string{"png", "gif", "apng", "webp"} {
		asset := p.NextID
		p.NextID++
		path := filepath.Join(dir, "sticker."+ext)
		media, err := loadSticker(path)
		if err != nil {
			t.Fatal(err)
		}
		if ext != "png" && (len(media.frames) < 2 || channelDelta(media.at(0), media.at(3)) == 0) {
			t.Fatalf("%s fixture did not animate: %d frames", ext, len(media.frames))
		}
		p.Assets = append(p.Assets, edit.Asset{ID: asset, Path: path, Frames: 1, Sticker: true, Silent: true})
		add(edit.Item{Track: 2, Start: 168 + i*12, Duration: 12, Kind: edit.StickerItem, Asset: asset,
			Style: edit.Style{Scale: 100, Opacity: 100, Gain: 100, Saturation: 100, X: 25, Y: 15},
			Look:  edit.Look{Rotation: -16, FlipY: i%2 == 0, Loop: edit.Animation{Kind: "bounce", Frames: 12}}})
	}
	p.CaptionStyle = edit.CaptionStyle{Text: edit.WordArt[4].Style, Y: 35}
	p.Captions = []edit.Caption{
		{Start: 0, End: 108, Text: "统一字幕 1"},
		{Start: 108, End: 216, Text: "单条字幕 2", Style: edit.CaptionStyle{Text: edit.WordArt[7].Style, X: 12, Y: 33}},
	}
	if err := edit.Save(filepath.Join(dir, "styled.yijian"), p); err != nil {
		t.Fatal(err)
	}
	pool := previewPool{readers: map[int]*Preview{}}
	defer pool.renderer.close()
	var frames, delta int
	err := exportScene(context.Background(), p, filepath.Join(dir, "styled.mp4"), 720, nil, func(at int, actual *image.RGBA) {
		expected, err := pool.frame(p, at, 720)
		if err != nil {
			t.Fatal(err)
		}
		delta = max(delta, channelDelta(expected.img, actual))
		frames++
		if at%12 == 6 || at >= 168 && at%12 == 2 {
			savePNG(t, filepath.Join(dir, fmt.Sprintf("preencode-%03d.png", at)), actual)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if frames != 216 || delta != 0 {
		t.Fatalf("preview/export mismatch: %d frames, maximum %d", frames, delta)
	}
	t.Logf("%d preview and encoder input frames matched exactly", frames)
}

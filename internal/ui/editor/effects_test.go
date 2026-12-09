//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"
	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func channelDelta(a, b *image.RGBA) int {
	if a.Rect.Size() != b.Rect.Size() {
		return 256
	}
	var delta int
	for y := range a.Rect.Dy() {
		for x := range a.Rect.Dx() * 4 {
			p, q := int(a.Pix[y*a.Stride+x]), int(b.Pix[y*b.Stride+x])
			delta = max(delta, p-q, q-p)
		}
	}
	return delta
}

func TestEffectsGPUPixels(t *testing.T) {
	if runtime.GOOS != "darwin" && (os.Getenv("YIJIAN_WINDOW_VIDEO_TEST") != "1" || readGPUPreview == nil) {
		t.Skip("requires the GPU diagnostic driver")
	}
	pixelsDir := os.Getenv("YIJIAN_EFFECTS_PIXELS")
	savePixels := func(t *testing.T, name string, cpu, gpu *image.RGBA) {
		t.Helper()
		if pixelsDir != "" {
			savePNG(t, filepath.Join(pixelsDir, name+"-cpu.png"), cpu)
			savePNG(t, filepath.Join(pixelsDir, name+"-gpu.png"), gpu)
		}
	}
	const short = 180
	base := edit.New("effect pixels")
	w, h := base.Ratio.Dimensions(short)
	base.Lanes = 4
	base.Assets = []edit.Asset{{ID: 1, Frames: 120}, {ID: 2, Frames: 120}}
	a := edit.Item{ID: 3, Asset: 1, Duration: 32}
	b := edit.Item{ID: 4, Asset: 2, Start: 32, Duration: 32}
	o := edit.Item{ID: 5, Track: 1, Asset: 2, Duration: 64, Style: edit.Style{Scale: 66, Opacity: 70, Saturation: 100, Gain: 100}}
	img := [2]*image.RGBA{image.NewRGBA(image.Rect(0, 0, w, h)), image.NewRGBA(image.Rect(0, 0, w, h))}
	for i, src := range img {
		for y := range h {
			for x := range w {
				src.SetRGBA(x, y, color.RGBA{R: byte((x*3 + i*125) % 250), G: byte((y*4 + i*77) % 250), B: byte((x + y + i*56) % 250), A: 255})
			}
		}
	}
	var r sceneRenderer
	defer r.close()
	fetch := func(c edit.Item, n int) (picture, error) { return picture{img: img[c.Asset-1], pts: int64(n)}, nil }
	cpu, err := engine.OpenCPUComposition(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer cpu.Close()
	var surface *engine.PreviewSurface
	var sequence uint64
	var backend string
	var draw func() (*image.RGBA, error)
	var fallback *image.RGBA
	if runtime.GOOS != "darwin" {
		win := engine.NewWindowPreview(func(path string) { backend = path })
		page := func(c *ui.Context) {
			ui.Div(c, layout.W(float32(w)), layout.H(float32(h))).Paint(func(l *paint.List, r geom.Rect) {
				if surface != nil {
					l.External(surface.Texture(r, sequence))
				}
			})
		}
		d, _, closeDriver, name, err := newDrawDriver(page, ui.DriverOptions{Width: float32(w), Height: float32(h)})
		if err != nil {
			t.Fatal(err)
		}
		defer closeDriver()
		draw = func() (*image.RGBA, error) {
			d.Frame()
			if backend == "" || strings.HasPrefix(backend, "CPU") {
				return nil, fmt.Errorf("%s used %q", name, backend)
			}
			return readGPUPreview()
		}
		verify := func(name string, p edit.Project, frame int) {
			t.Helper()
			t.Run(name, func(t *testing.T) {
				scene, err := r.prepare(p, frame, short, fetch)
				if err != nil {
					t.Fatal(err)
				}
				fallback = image.NewRGBA(img[0].Rect)
				if err := cpu.Compose(scene.layers, fallback.Pix); err != nil {
					t.Fatal(err)
				}
				sequence++
				surface = win.Surface(scene.size, scene.layers, func() *image.RGBA { return fallback })
				got, err := draw()
				if err != nil {
					t.Fatal(err)
				}
				savePixels(t, name, fallback, got)
				if diff := channelDelta(got, fallback); diff > 4 {
					t.Fatalf("%s maximum error %d", backend, diff)
				}
				t.Logf("%s max error %d", backend, channelDelta(got, fallback))
			})
		}
		effectsPixelCases(base, a, b, o, verify)
		return
	}
	effectsPixelCases(base, a, b, o, func(name string, p edit.Project, frame int) {
		t.Run(name, func(t *testing.T) {
			scene, err := r.prepare(p, frame, short, fetch)
			if err != nil {
				t.Fatal(err)
			}
			if name == "cutout-combined-transformed" && scene.layers[1].Cutout == nil {
				t.Fatal("combined cutout did not reach the compositor")
			}
			want := image.NewRGBA(img[0].Rect)
			if err := cpu.Compose(scene.layers, want.Pix); err != nil {
				t.Fatal(err)
			}
			got, err := scene.compose(&r)
			if err != nil {
				t.Fatal(err)
			}
			savePixels(t, name, want, got)
			diff := channelDelta(got, want)
			t.Logf("Metal max error %d", diff)
			if diff > 4 {
				t.Fail()
			}
		})
	})
}

func effectsPixelCases(base edit.Project, a, b, o edit.Item, verify func(string, edit.Project, int)) {
	for _, preset := range edit.Filters[1:] {
		c := a
		c.Look = edit.Look{Filter: preset.ID, Strength: 83}
		p := base
		p.Items = []edit.Item{c}
		verify("filter-"+preset.ID, p, 12)
	}
	for _, preset := range edit.TransitionKinds {
		p := base
		p.Items = []edit.Item{a, b}
		p.Transitions = []edit.Transition{{Left: a.ID, Right: b.ID, Frames: 9, Kind: preset.ID}}
		kind := preset.ID
		if kind == "" {
			kind = "dissolve"
		}
		verify("transition-"+kind, p, 35)
	}
	for _, preset := range edit.Effects {
		p := base
		p.Items = []edit.Item{a, o, {ID: 6, Track: 2, Kind: edit.EffectItem, Text: preset.ID, Duration: 31, Look: edit.Look{Strength: 79}}}
		verify("effect-"+preset.ID, p, 2)
	}
	for _, preset := range edit.BlendModes {
		c := o
		c.Look = edit.Look{Blend: preset.ID, Rotation: 22.25, FlipX: true, FlipY: true, CropLeft: 13, CropBottom: 9}
		p := base
		p.Items = []edit.Item{a, c}
		name := preset.ID
		if name == "" {
			name = "normal"
		}
		verify("transform-"+name, p, 12)
	}
	for _, preset := range edit.Animations[1:] {
		c := o
		c.Look = edit.Look{In: edit.Animation{Kind: preset.ID, Frames: 24}, Out: edit.Animation{Kind: preset.ID, Frames: 30}, Loop: edit.Animation{Kind: preset.ID, Frames: 25}}
		p := base
		p.Items = []edit.Item{a, c}
		verify("animation-"+preset.ID, p, 5)
	}
	p := base
	a.Style = edit.Style{Scale: 100, Opacity: 100, Light: -7, Saturation: 121, Gain: 100}
	a.Look = edit.Look{Contrast: 12, Temperature: -15, Tint: 21, Highlights: -12, Shadows: 25, Sharpen: 30, Vignette: 30}
	p.Items = []edit.Item{a, o, {ID: 6, Track: 2, Kind: edit.EffectItem, Text: "blur", Duration: 31, Look: edit.Look{Strength: 54}},
		{ID: 7, Track: 3, Kind: edit.EffectItem, Text: "grain", Duration: 31, Look: edit.Look{Strength: 39}}}
	verify("adjust-and-stack", p, 12)

	for _, preset := range edit.MaskKinds[1:] {
		for _, invert := range []bool{false, true} {
			layer := o
			layer.Mask = edit.DefaultMask(preset.ID)
			layer.Mask.Feather, layer.Mask.Rotation, layer.Mask.Invert = 27, 21, invert
			p := base
			p.Items = []edit.Item{a, layer}
			name := "mask-" + preset.ID
			if invert {
				name += "-inverted"
			}
			verify(name, p, 12)
		}
	}
	overlay := o
	overlay.Chroma = edit.Chroma{Enabled: true, Color: 0x649958, Strength: 33, Smooth: 42, Spill: 50}
	p = base
	p.Items = []edit.Item{a, overlay}
	verify("chroma-key", p, 12)
	overlay.Mask = edit.DefaultMask("rectangle")
	overlay.Mask.Round, overlay.Mask.Feather, overlay.Mask.Rotation = 65, 13, 23
	overlay.Look = edit.Look{Rotation: 13.5, Sharpen: 21}
	p.Items = []edit.Item{a, overlay}
	verify("cutout-combined-transformed", p, 12)

	p.Assets[0].Path, p.Assets[1].Path = "a.mov", "b.mov"
	p.NextID = 10
	h := edit.NewHistory(p)
	if h.SetKeyframe(o.ID, edit.KeyX, 0, -30, edit.EaseInOut) &&
		h.SetKeyframe(o.ID, edit.KeyX, 25, 20, edit.Linear) &&
		h.SetKeyframe(o.ID, edit.KeyScale, 0, 55, edit.EaseOut) &&
		h.SetKeyframe(o.ID, edit.KeyScale, 25, 135, edit.Linear) {
		verify("keyframe-transform", h.Project(), 12)
	}
}

func TestStretchPreservesPitchAtRateEndpoints(t *testing.T) {
	const input = 12000
	raw := make([]byte, input*4)
	for i := range input {
		s := uint16(int16(14000 * math.Sin(2*math.Pi*440*float64(i)/48000)))
		binary.LittleEndian.PutUint16(raw[i*4:], s)
		binary.LittleEndian.PutUint16(raw[i*4+2:], s)
	}
	for _, rate := range []int{10, 50, 200, 1000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			var out bytes.Buffer
			n := input * 100 / rate
			if err := stretchPCM(context.Background(), bytes.NewReader(raw), &out, 0, input, n, rate); err != nil {
				t.Fatal(err)
			}
			if out.Len() != n*4 {
				t.Fatalf("length %d", out.Len())
			}
			peak, best := 0, 0.0
			for hz := 360; hz <= 520; hz++ {
				re, im := 0.0, 0.0
				for i := range n {
					x := float64(int16(binary.LittleEndian.Uint16(out.Bytes()[i*4:])))
					sin, cos := math.Sincos(2 * math.Pi * float64(hz*i) / 48000)
					re += x * cos
					im += x * sin
				}
				if power := re*re + im*im; power > best {
					best, peak = power, hz
				}
			}
			t.Logf("dominant frequency %d Hz", peak)
			if peak < 435 || peak > 445 {
				t.Fail()
			}
		})
	}
}

func probeEffectFixture(path string) (edit.Asset, error) {
	info, n, err := Probe(path)
	return edit.Asset{Path: path, Frames: n, Silent: !info.HasAudio}, err
}

func TestEffectsExportReadback(t *testing.T) {
	dir := os.Getenv("YIJIAN_EFFECTS_REPORT")
	if dir == "" {
		t.Skip("set YIJIAN_EFFECTS_REPORT to a staged report directory")
	}
	a, err := probeEffectFixture(filepath.Join(dir, "source-a.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := probeEffectFixture(filepath.Join(dir, "source-b.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	h := edit.NewHistory(edit.New("Effects and speed readback"))
	if err := h.ImportAssets([]edit.Asset{a, b}); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	first, added := p.Items[0], p.Items[1]
	if !h.Remove(added.ID) || !h.Trim(first.ID, false, 24) || !h.SetSpeed(first.ID, 200) {
		t.Fatal("speed fixture")
	}
	for i, filter := range edit.Filters[1:] {
		asset := p.Assets[(i+1)%2].ID
		id, ok := h.Add(asset, h.Project().MainLength(), 0, 12)
		if !ok {
			t.Fatalf("add %s", filter.ID)
		}
		item, _ := h.Project().Item(id)
		look := edit.Look{Filter: filter.ID, Strength: 83}
		if i > 0 {
			look.Rotation = float64(i-5) * 5.25
			look.FlipX, look.FlipY = i%2 == 0, i%3 == 0
			look.CropTop, look.CropLeft = 5, 7
			look.In = edit.Animation{Kind: edit.Animations[1+i%4].ID, Frames: 5}
			look.Out = edit.Animation{Kind: edit.Animations[1+(i+1)%4].ID, Frames: 5}
			look.Loop = edit.Animation{Kind: edit.Animations[1+(i+2)%4].ID, Frames: 8}
			look.Contrast, look.Temperature, look.Tint = 12, -13, 22
			look.Highlights, look.Shadows, look.Sharpen, look.Vignette = -16, 14, 22, 16
		}
		style := item.Appearance()
		style.Light, style.Saturation = 9, 110
		if !h.SetAppearance(id, style, "", look, 100) {
			t.Fatalf("set filter %s", filter.ID)
		}
		if i > 0 && i <= len(edit.TransitionKinds) && !h.SetTransition(id, 6, edit.TransitionKinds[i-1].ID) {
			t.Fatalf("set transition %d", i)
		}
	}
	for i, blend := range edit.BlendModes {
		start := 24 + 12*i
		id, ok := h.Add(p.Assets[1].ID, start, 1, 10)
		if !ok {
			t.Fatalf("overlay %s", blend.Name)
		}
		item, _ := h.Project().Item(id)
		style := item.Appearance()
		style.Scale, style.Opacity, style.Gain = 48, 67, 0
		style.X, style.Y = 21, -15
		if !h.SetAppearance(id, style, "", edit.Look{Blend: blend.ID}, 100) {
			t.Fatalf("apply blend %s", blend.Name)
		}
	}
	for i, preset := range edit.Effects {
		id, ok := h.AddEffect(preset.ID, 24+12*i)
		if !ok || !h.SetEffect(id, 9, 76) {
			t.Fatalf("apply effect %s", preset.ID)
		}
	}
	p = h.Project()
	dst := filepath.Join(dir, "effects.mp4")
	if err := edit.Save(filepath.Join(dir, "effects.yijian"), p); err != nil {
		t.Fatal(err)
	}
	pool := previewPool{readers: make(map[int]*Preview)}
	defer func() {
		for _, r := range pool.readers {
			r.source.reader.Close()
		}
		pool.renderer.close()
	}()
	frames := 0
	if err := exportScene(context.Background(), p, dst, 720, nil, func(at int, got *image.RGBA) {
		want, err := pool.frame(p, at, 720)
		if err != nil {
			t.Fatal(err)
		}
		if diff := channelDelta(got, want.img); diff != 0 {
			t.Fatalf("frame %d preview/encode delta %d", at, diff)
		}
		if at == 7 || at >= 24 && (at-24)%12 == 3 {
			savePNG(t, filepath.Join(dir, fmt.Sprintf("preencode-%03d.png", at)), got)
		}
		frames++
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d frames, max preview/pre-encode error 0", frames)
}

func TestEffectsControlsAndScreenshots(t *testing.T) {
	out := os.Getenv("YIJIAN_EFFECTS_SCREENS")
	if out == "" {
		t.Skip("set YIJIAN_EFFECTS_SCREENS and YIJIAN_EFFECTS_REPORT")
	}
	dir := os.Getenv("YIJIAN_EFFECTS_REPORT")
	a, err := probeEffectFixture(filepath.Join(dir, "source-a.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := probeEffectFixture(filepath.Join(dir, "source-b.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	h := edit.NewHistory(edit.New("画面效果"))
	if err := h.ImportAssets([]edit.Asset{a, b}); err != nil {
		t.Fatal(err)
	}
	first := h.Project().Items[0]
	if !h.Trim(first.ID, false, 36) {
		t.Fatal("trim")
	}
	e := NewController()
	defer e.Close()
	e.open(filepath.Join(t.TempDir(), "screens.yijian"), h.Project())
	v := &View{Editor: e}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1600, Height: 1000, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	e.Seek(44)
	waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
	capture := func(name string) { t.Helper(); savePNG(t, filepath.Join(out, name+".png"), d.Frame()) }
	click(t, d, "转场")
	capture("transition")
	click(t, d, "推转场")
	act(t, d, a11y.RoleSpinButton, "转场帧数", a11y.SetValue, "12")
	click(t, d, "应用")
	if edge, ok := e.Project().Transition(e.SelectedID); !ok || edge.Kind != "push" || edge.Frames != 12 {
		t.Fatalf("transition: %+v", edge)
	}
	click(t, d, "滤镜分类")
	click(t, d, "青橙滤镜")
	capture("filter")
	click(t, d, "动画")
	selectOption(t, d, "入场动画", "旋入")
	click(t, d, "应用")
	capture("animation")
	click(t, d, "变速")
	click(t, d, "2×")
	click(t, d, "应用")
	capture("speed")
	item, _ := e.Project().Item(e.SelectedID)
	if item.Speed() != 200 || item.Look.In.Kind != "spin" || item.Look.Filter != "teal" {
		t.Fatalf("inspector state: %+v", item)
	}
	e.Seek(item.Start + 16)
	waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && !v.canvasRotate.Empty() })
	handle, center := v.canvasRotate.Center(), v.canvasBox.Center()
	d.Drag(handle, geom.Pt(center.X+60, center.Y))
	item, _ = e.Project().Item(e.SelectedID)
	if math.Abs(item.Look.Rotation) < 10 {
		t.Fatalf("rotation handle yielded %f", item.Look.Rotation)
	}
	click(t, d, "特效分类")
	click(t, d, "老电影颗粒特效")
	capture("effect")
	item, _ = e.Project().Item(e.SelectedID)
	if item.Kind != edit.EffectItem {
		t.Fatalf("effect not selected: %+v", item)
	}
	e.Undo()
	e.Redo()
	if item, ok := e.Project().Item(item.ID); !ok || item.Kind != edit.EffectItem {
		t.Fatal("effect undo/redo")
	}
}

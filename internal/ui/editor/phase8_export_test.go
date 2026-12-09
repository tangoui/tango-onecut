//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"onecut/internal/core/edit"
)

func TestPhase8Export(t *testing.T) {
	dir := os.Getenv("YIJIAN_PHASE8_FIXTURES")
	out := os.Getenv("YIJIAN_PHASE8_EXPORT")
	if dir == "" || out == "" {
		t.Skip("requires the phase 8 synthetic media")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	type scenario struct {
		name   string
		source string
		config func(*edit.History, int) bool
	}
	cases := []scenario{
		{"baseline60", "green-60.mov", func(*edit.History, int) bool { return true }},
		{"baseline30", "green-30.mov", func(*edit.History, int) bool { return true }},
		{"reverse", "green-60.mov", func(h *edit.History, id int) bool { return h.SetReverse(id, true) }},
		{"curve", "tone-60.mov", func(h *edit.History, id int) bool {
			return h.SetSpeedCurve(id, []edit.SpeedPoint{{At: 0, Rate: 50}, {At: .5, Rate: 200}, {At: 1, Rate: 200}})
		}},
		{"keyframes", "green-60.mov", func(h *edit.History, id int) bool {
			return h.SetKeyframe(id, edit.KeyX, 0, -25, edit.EaseInOut) &&
				h.SetKeyframe(id, edit.KeyX, 59, 30, edit.Linear) &&
				h.SetKeyframe(id, edit.KeyScale, 0, 65, edit.EaseOut) &&
				h.SetKeyframe(id, edit.KeyScale, 59, 120, edit.Linear)
		}},
		{"chroma", "green-60.mov", func(h *edit.History, id int) bool {
			return h.SetCutouts(id, edit.Mask{}, edit.Chroma{Enabled: true, Color: 0x00ff00, Strength: 35, Smooth: 25, Spill: 60})
		}},
	}
	for _, shape := range edit.MaskKinds[1:] {
		cases = append(cases, scenario{"mask-" + shape.ID, "green-60.mov", func(h *edit.History, id int) bool {
			m := edit.DefaultMask(shape.ID)
			m.Invert, m.Feather, m.Rotation = true, 21, 15
			return h.SetCutouts(id, m, edit.Chroma{})
		}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			h := edit.NewHistory(edit.New(tc.name))
			source := filepath.Join(dir, tc.source)
			if err := h.Import(source, 180); err != nil {
				t.Fatal(err)
			}
			id := h.Project().Items[0].ID
			if !h.Trim(id, false, 60) || !tc.config(h, id) {
				t.Fatal("draft setup failed")
			}
			p := h.Project()
			pool := previewPool{readers: make(map[int]*Preview)}
			defer func() {
				for _, preview := range pool.readers {
					preview.source.reader.Close()
				}
				pool.renderer.close()
			}()
			o := defaultExportOptions()
			o.Short, o.FPS = 480, 60
			frames, maxDelta := 0, 0
			unique := make(map[int64]struct{})
			err := exportWithOptions(ctx, p, filepath.Join(out, tc.name+".mp4"), o, nil, func(i int, img *image.RGBA) {
				pic, err := pool.frameAt(p, float64(i)*.5, .5, o.shortSide())
				if err != nil {
					t.Fatal(err)
				}
				maxDelta = max(maxDelta, channelDelta(img, pic.img))
				unique[pic.pts] = struct{}{}
				frames++
			})
			if err != nil {
				t.Fatal(err)
			}
			if maxDelta != 0 || frames != p.Length()*2 {
				t.Fatalf("frames=%d, maximum preview/pre-encode error=%d", frames, maxDelta)
			}
			if expected := map[string]int{"baseline60": 120, "baseline30": 60, "reverse": 120}[tc.name]; expected != 0 && len(unique) != expected {
				t.Fatalf("%d unique source timestamps, want %d", len(unique), expected)
			}
			t.Logf("frames=%d, unique-source-pts=%d, max preview/pre-encode error=%d", frames, len(unique), maxDelta)
		})
	}
}

func TestPhase8ReverseProxy(t *testing.T) {
	root := os.Getenv("YIJIAN_PHASE8_FIXTURES")
	if root == "" {
		t.Skip("requires the 60 fps fixture")
	}
	asset := edit.Asset{Path: filepath.Join(root, "green-60.mov"), Frames: 180}
	item := edit.Item{In: 23, Duration: 90}
	start := time.Now()
	progress := 0.0
	p, err := makeReverseProxy(t.Context(), asset, item, func(n float64) { progress = n })
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	// A seek can retain the frame immediately before the segment's start
	// when it covers the rounded microsecond boundary.
	if len(p.frames) < 180 || len(p.frames) > 181 || progress != 1 {
		t.Fatalf("frames=%d, progress=%.2f", len(p.frames), progress)
	}
	pic, err := newPreview(asset.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer pic.close()
	raw := make([]byte, previewBytes)
	for i := len(p.frames) - 1; i >= 0; i -= 11 {
		at := p.frames[i].pts + 3000
		if _, err := p.read(at, raw); err != nil {
			t.Fatal(err)
		}
		want, err := pic.at(at, false)
		if err != nil {
			t.Fatal(err)
		}
		tmp := append([]byte(nil), raw...)
		if delta := channelDelta(frameImage(tmp), want.img); delta != 0 {
			t.Fatalf("proxy frame %d max pixel error %d", i, delta)
		}
	}
	t.Logf("%d frames, %d bytes, generated in %s including verification", len(p.frames), p.size(), time.Since(start))
}

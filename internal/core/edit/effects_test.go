package edit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSpeedMappingAndSplit(t *testing.T) {
	h := NewHistory(New("speed"))
	if err := h.Import("source.mp4", 101); err != nil {
		t.Fatal(err)
	}
	id := h.Project().Items[0].ID
	if !h.SetSpeed(id, 250) {
		t.Fatal("set speed")
	}
	p := h.Project()
	if p.Length() != 41 {
		t.Fatalf("length %d", p.Length())
	}
	for at, want := range map[int]int{0: 0, 1: 2, 3: 7, 40: 100} {
		if _, got, ok := p.Sample(at); !ok || got != want {
			t.Fatalf("sample %d = %d, %t", at, got, ok)
		}
	}
	if !h.SplitItem(id, 3) {
		t.Fatal("split")
	}
	for frame := range p.Length() {
		_, want, _ := p.Sample(frame)
		_, got, _ := h.Project().Sample(frame)
		if got != want {
			t.Fatalf("split shifted source at %d by %d", frame, got-want)
		}
	}
	if !h.Undo() || !h.SetSpeed(id, 10) || h.Project().Length() != 1010 ||
		!h.SetSpeed(id, 1000) || h.Project().Length() != 11 ||
		!h.SetSpeed(id, 100) || h.Project().Length() != 101 {
		t.Fatal("changing rate lost source span")
	}
}

func TestAnimationInterpolation(t *testing.T) {
	c := Item{Start: 10, Duration: 31}
	c.Look.In = Animation{Kind: "slide", Frames: 10}
	c.Look.Out = Animation{Kind: "fade", Frames: 10}
	c.Look.Loop = Animation{Kind: "spin", Frames: 20}
	for _, test := range []struct {
		frame                int
		x, opacity, rotation float64
	}{{10, -1, 1, 0}, {15, -.5, 1, 90}, {20, 0, 1, 180}, {35, 0, .5, 90}, {40, 0, 0, 180}} {
		got := c.Motion(test.frame)
		if got.X != test.x || got.Opacity != test.opacity || got.Rotation != test.rotation {
			t.Fatalf("frame %d: %+v", test.frame, got)
		}
	}
}

func TestDraftV5EffectsDefaults(t *testing.T) {
	h := NewHistory(New("old"))
	if err := h.Import("source.mov", 40); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	p.Version = 5
	p.Tracks = map[int]TrackState{0: {Hidden: true}}
	p.Items[0].Style = Style{Scale: 100, Opacity: 100, Saturation: 100, Gain: 100, Filter: "mono"}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	q, _, err := Load(path)
	if err != nil || q.Version != Version || !q.Track(0).Hidden || (Item{}).Speed() != 100 {
		t.Fatalf("migration = %+v, %v", q, err)
	}
	if look := q.Items[0].Look; look.Filter != "mono" || look.Strength != 100 {
		t.Fatalf("migrated filter = %+v", look)
	}
}

func TestEffectTrackHistory(t *testing.T) {
	h := NewHistory(New("effects"))
	if err := h.Import("source.mp4", 100); err != nil {
		t.Fatal(err)
	}
	id, ok := h.AddEffect("mosaic", 10)
	c, exists := h.Project().Item(id)
	if !ok || !exists || c.Kind != EffectItem || c.Track == 0 || c.Look.Strength != 100 {
		t.Fatalf("effect = %+v", c)
	}
	look := c.Look
	look.Strength = 35
	if !h.SetLook(id, look, 100) || !h.Undo() || !h.Redo() {
		t.Fatal("history")
	}
	c, _ = h.Project().Item(id)
	if c.Look.Strength != 35 {
		t.Fatalf("strength = %d", c.Look.Strength)
	}
}

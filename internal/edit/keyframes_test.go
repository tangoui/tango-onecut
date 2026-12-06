package edit

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionSevenMigrationAndAnimatedDraftRoundTrip(t *testing.T) {
	dir := t.TempDir()
	old := New("v7")
	old.Version = 7
	old.Assets = []Asset{{ID: 1, Path: "clip.mov", Frames: 60}}
	old.Items = []Item{{ID: 2, Asset: 1, Duration: 60}}
	old.NextID = 3
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "draft.yijian")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(path)
	if err != nil || p.Version != Version || p.Items[0] != old.Items[0] {
		t.Fatalf("v7 migration: %+v, %v", p, err)
	}
	h := NewHistory(p)
	mask := DefaultMask("star")
	key := Chroma{Enabled: true, Color: 0x00ff00, Strength: 35}
	if !h.SetCutouts(2, mask, key) || !h.SetKeyframe(2, KeyMaskFeather, 20, 45, EaseOut) ||
		!h.SetSpeedCurve(2, []SpeedPoint{{0, 60}, {1, 180}}) || !h.SetReverse(2, true) {
		t.Fatal("setup")
	}
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := Load(path)
	if err != nil || len(reopened.Items) != 1 {
		t.Fatalf("opening animated draft: %v", err)
	}
	item := reopened.Items[0]
	if !item.Reversed || item.Curve == nil || item.ValueAt(KeyMaskFeather, 20) != 45 || item.Mask != mask || item.Chroma != key {
		t.Fatalf("round trip: %+v", item)
	}
}

func TestKeyframeInterpolationAndEdits(t *testing.T) {
	h := NewHistory(New("keyframes"))
	if err := h.Import(filepath.Join(t.TempDir(), "clip.mov"), 90); err != nil {
		t.Fatal(err)
	}
	id := h.Project().Items[0].ID
	if !h.SetKeyframe(id, KeyX, 0, 0, EaseIn) || !h.SetKeyframe(id, KeyX, 60, 100, Linear) {
		t.Fatal("could not add keyframes")
	}
	check := func(item Item, at, want float64) {
		t.Helper()
		if got := item.ValueAt(KeyX, at); math.Abs(got-want) > 1e-9 {
			t.Fatalf("position at %v = %v, want %v", at, got, want)
		}
	}
	check(h.Project().Items[0], 30, 25)
	if !h.SplitItem(id, 30) {
		t.Fatal("could not split")
	}
	right := h.Project().Items[1]
	check(right, 15, 56.25)
	if !h.Trim(right.ID, true, 36) {
		t.Fatal("could not trim")
	}
	check(h.Project().Items[1], 9, 56.25)
	if !h.SetSpeed(right.ID, 200) {
		t.Fatal("could not change speed")
	}
	check(h.Project().Items[1], 4.5, 56.25)
	if !h.Undo() || !h.Redo() {
		t.Fatal("undo/redo failed")
	}
	check(h.Project().Items[1], 4.5, 56.25)
}

func TestSubframeSampling(t *testing.T) {
	h := NewHistory(New("60 fps"))
	if err := h.Import(filepath.Join(t.TempDir(), "clip.mov"), 30); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	for _, tc := range []struct{ at, want float64 }{{0, 0}, {.5, .5}, {1, 1}, {29.5, 29.5}} {
		if scene := p.SceneAt(tc.at); len(scene) != 1 || scene[0].SourcePosition != tc.want {
			t.Fatalf("scene at %g: %+v", tc.at, scene)
		}
	}
}

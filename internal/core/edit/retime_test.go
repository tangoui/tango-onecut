package edit

import (
	"math"
	"path/filepath"
	"testing"
)

func TestReverseAndCurveMapping(t *testing.T) {
	h := NewHistory(New("retime"))
	if err := h.Import(filepath.Join(t.TempDir(), "clip.mp4"), 120); err != nil {
		t.Fatal(err)
	}
	id := h.Project().Items[0].ID
	if !h.SetReverse(id, true) {
		t.Fatal("reverse failed")
	}
	reversed := h.Project().Items[0]
	if reversed.SourceAt(0) != 119 || reversed.SourceAt(119) != 0 {
		t.Fatalf("reversed range: %v to %v", reversed.SourceAt(0), reversed.SourceAt(119))
	}
	if !h.SetSpeedCurve(id, []SpeedPoint{{0, 50}, {1, 250}}) {
		t.Fatal("curve failed")
	}
	curved := h.Project().Items[0]
	if curved.Duration != 80 || math.Abs(curved.SourcePosition(40)-80) > .01 {
		t.Fatalf("curve duration=%d, midpoint=%g", curved.Duration, curved.SourcePosition(40))
	}
	if !h.SplitItem(id, 40) {
		t.Fatal("split failed")
	}
	p := h.Project()
	for offset := range 80 {
		i, at := 0, offset
		if offset >= 40 {
			i, at = 1, offset-40
		}
		diff := p.Items[i].SourcePosition(float64(at)) - curved.SourcePosition(float64(offset))
		if math.Abs(diff) > .01 {
			t.Fatalf("mapping at %d changed by %.5f", offset, diff)
		}
	}
}

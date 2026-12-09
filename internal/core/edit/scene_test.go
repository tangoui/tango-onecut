package edit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSceneLayerOrderAndTransition(t *testing.T) {
	h := NewHistory(New("composition"))
	if err := h.Import("a.mov", 180); err != nil {
		t.Fatal(err)
	}
	if err := h.Import("b.mp4", 180); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	left, right := p.Items[0], p.Items[1]
	if !h.Trim(left.ID, false, 120) {
		t.Fatal("could not reserve source tail")
	}
	if !h.Dissolve(right.ID, 24) {
		t.Fatal("could not create dissolve between contiguous clips")
	}
	textID, ok := h.AddOverlay(TextItem, "标题", 120)
	if !ok {
		t.Fatal("could not create title")
	}
	p = h.Project()
	layers := p.Scene(131)
	if len(layers) != 3 || layers[0].Item.ID != left.ID || layers[0].Source != 131 ||
		layers[1].Item.ID != right.ID || layers[1].Source != 11 || layers[1].Mix <= 0 || layers[1].Mix >= 1 ||
		layers[2].Item.ID != textID {
		t.Fatalf("wrong composition: %+v", layers)
	}
	if !h.Undo() || len(h.Project().Scene(131)) != 2 || !h.Redo() {
		t.Fatal("undo/redo overlay")
	}
}

func TestVersionTwoKeepsLayerOrderAndDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.yijian")
	data := []byte(`{"version":2,"name":"legacy","assets":[{"id":1,"path":"source.mov","frames":100}],"items":[{"id":2,"asset":1,"track":0,"start":0,"in":0,"duration":60},{"id":3,"asset":1,"track":1,"start":10,"in":20,"duration":40,"anchor":2}],"magnet":true,"lanes":2,"nextID":4}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	layers := p.Scene(24)
	if p.Version != Version || len(layers) != 2 || layers[0].Source != 24 || layers[1].Source != 34 ||
		layers[1].Item.Appearance().Opacity != 100 || layers[1].Item.Appearance().Gain != 100 || layers[1].Item.Anchor != 2 {
		t.Fatalf("version two migration: %+v %+v", p, layers)
	}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	reopened, recovered, err := Load(path)
	if err != nil || recovered || reopened.Version != Version || reopened.Items[1] != p.Items[1] {
		t.Fatalf("v3 save: %+v %v %v", reopened, recovered, err)
	}
}

func TestTransitionHoldsLastFrameAfterTail(t *testing.T) {
	h := NewHistory(New("hold tail"))
	if err := h.Import("left.mp4", 30); err != nil {
		t.Fatal(err)
	}
	if err := h.Import("right.mp4", 30); err != nil {
		t.Fatal(err)
	}
	left, right := h.Project().Items[0], h.Project().Items[1]
	if !h.Trim(left.ID, false, 28) || !h.SetTransition(right.ID, 8, "push") {
		t.Fatal("transition with a short source tail")
	}
	p := h.Project()
	for i, want := range []int{28, 29, 29, 29, 29, 29, 29, 29} {
		layers := p.Scene(28 + i)
		if len(layers) != 2 || layers[0].Source != want || layers[1].Source != i {
			t.Fatalf("transition frame %d: %+v", i, layers)
		}
	}
}

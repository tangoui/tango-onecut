package edit

import "testing"

func TestRemovePausesRipplesAllTracksAndCaptions(t *testing.T) {
	h := NewHistory(New("pause"))
	if err := h.Import("a.mov", 120); err != nil {
		t.Fatal(err)
	}
	a := h.Project().Items[0]
	if _, ok := h.Add(a.Asset, 20, 1, 90); !ok {
		t.Fatal("second layer")
	}
	if !h.ReplaceCaptions([]Caption{{Start: 15, End: 50, Text: "你好"}, {Start: 80, End: 100, Text: "hello"}}) {
		t.Fatal("captions")
	}
	if !h.RemoveRanges([]Interval{{Start: 30, End: 45}, {Start: 65, End: 75}}) {
		t.Fatal("pause cut")
	}
	p := h.Project()
	if p.Length() != 95 || len(p.Items) != 6 || p.Captions[0].End != 35 || p.Captions[1].Start != 55 {
		t.Fatalf("result: %+v", p)
	}
	if !h.Undo() || h.Project().Length() != 120 || len(h.Project().Items) != 2 || h.Project().Captions[1].Start != 80 {
		t.Fatal("one undo must restore every edited layer")
	}
}

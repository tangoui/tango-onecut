package edit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestVersionNineAndAppearanceHistory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.yijian")
	old := `{"version":9,"name":"old","assets":[{"id":1,"path":"a.mov","frames":60}],"items":[{"id":2,"asset":1,"track":0,"start":0,"in":0,"duration":60}],"magnet":true,"lanes":1,"nextID":3}`
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(path)
	if err != nil || p.Version != Version || p.Cover != (Cover{}) || p.Fillers != nil || len(p.Lyrics) != 0 {
		t.Fatalf("migration: %+v, %v", p, err)
	}
	h := NewHistory(p)
	bg := CanvasBackground{Mode: BackgroundImage, Image: filepath.Join(dir, "images", "painting.png")}
	if !h.SetBackground(2, bg, true) ||
		!h.SetKeyframe(2, KeyRadius, 0, 0, Linear) || !h.SetKeyframe(2, KeyRadius, 20, 100, Linear) ||
		!h.SetCover(Cover{Kind: CoverFrame, Frame: 32}) ||
		!h.SetFillers("") || !h.ReplaceLyrics([]Caption{{Start: 15, End: 39, Text: "歌词"}}) {
		t.Fatal("failed to edit appearance or lyrics")
	}
	p = h.Project()
	if p.Items[0].Evaluated(5).Style.Radius != 25 || p.Fillers == nil || *p.Fillers != "" {
		t.Fatal("interpolation or custom empty list lost")
	}
	if !h.RemoveRanges([]Interval{{Start: 20, End: 30}}) || h.Project().Cover.Frame != 22 || h.Project().Lyrics[0].End != 29 {
		t.Fatal("ripple edit did not map cover and lyrics")
	}
	if !h.Undo() || !reflect.DeepEqual(h.Project(), p) || !h.Redo() || h.Project().Cover.Frame != 22 {
		t.Fatal("ripple edit did not round trip")
	}
	for range 7 {
		if !h.Undo() {
			t.Fatal("missing undo")
		}
	}
	if undone := h.Project(); undone.Cover != (Cover{}) || undone.Fillers != nil || len(undone.Lyrics) != 0 ||
		undone.Items[0].Background != (CanvasBackground{}) || undone.Items[0].Keys != nil {
		t.Fatal("appearance, speech or lyrics undo was incomplete")
	}
	for range 7 {
		if !h.Redo() {
			t.Fatal("missing redo")
		}
	}
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	p, _, err = Load(path)
	if err != nil || !reflect.DeepEqual(h.Project(), p) {
		t.Fatalf("save/load did not preserve project: %v", err)
	}
}

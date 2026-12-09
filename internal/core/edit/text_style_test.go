package edit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTextPresetsAndMotion(t *testing.T) {
	if len(WordArt) < 12 || len(TextTemplates) < 6 || len(Stickers) < 24 {
		t.Fatal("overlay catalog is incomplete")
	}
	seen := map[string]bool{}
	for _, x := range append(append([]TextPreset(nil), WordArt...), TextTemplates...) {
		if seen[x.ID] || !x.Style.Valid() || x.Style == (TextStyle{}) || x.Text == "" {
			t.Fatalf("invalid preset: %+v", x)
		}
		seen[x.ID] = true
	}
	item := Item{Kind: TextItem, Start: 5, Duration: 30, Look: Look{In: Animation{"typewriter", 10}}}
	if item.Motion(5).Reveal != 0 || item.Motion(10).Reveal != .5 || item.Motion(15).Reveal != 1 {
		t.Fatal("unexpected typewriter interpolation")
	}
	item.Look = Look{Out: Animation{"pop", 10}, Loop: Animation{"swing", 20}}
	if m := item.Motion(10); m.Pop != 1 || m.Rotation == 0 {
		t.Fatalf("unexpected combined motion: %+v", m)
	}
	if m := item.Motion(item.End() - 1); m.Pop != 0 {
		t.Fatalf("unexpected last-frame pop: %+v", m)
	}
}

func TestVersionSixTextAndCaptionStyles(t *testing.T) {
	p := New("old text")
	p.Version, p.Lanes, p.NextID = 6, 2, 2
	p.Items = []Item{{ID: 1, Track: 1, Kind: TextItem, Duration: 30, Text: "标题", Style: Style{Scale: 100, Opacity: 100, Color: 0xff0000}}}
	p.Captions = []Caption{{Start: 0, End: 10, Text: "原字幕"}, {Start: 10, End: 20, Text: "其他字幕"}}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "v6.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	q, _, err := parse(path)
	if err != nil || q.Version != Version || q.Items[0].Typography() != DefaultTextStyle(0xff0000) || q.CaptionAppearance(q.Captions[0]) != DefaultCaptionStyle() {
		t.Fatalf("migrated draft: %+v, %v", q, err)
	}
	h := NewHistory(q)
	track := DefaultCaptionStyle()
	track.Text.Fill = 0xff5a80ff
	track.Y = 12
	if !h.SetCaptionStyle(track, false) || h.Project().CaptionAppearance(q.Captions[0]) != track {
		t.Fatal("caption did not inherit its track style")
	}
	lines := h.Project().Captions
	lines[0].Style = DefaultCaptionStyle()
	if !h.ReplaceCaptions(lines) || h.Project().CaptionAppearance(lines[0]) == track || h.Project().CaptionAppearance(lines[1]) != track {
		t.Fatal("caption override did not stay local")
	}
	if !h.SetCaptionStyle(track, true) || h.Project().Captions[0].Style != (CaptionStyle{}) || !h.Undo() || h.Project().Captions[0].Style != lines[0].Style || !h.Redo() {
		t.Fatal("applying the track style should be one undoable edit")
	}
}

package edit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClipClipboardRelocationAndHistory(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	h := NewHistory(New("源"))
	if err := h.Import(filepath.Join(from, "素材.mp4"), 60); err != nil {
		t.Fatal(err)
	}
	item := h.Project().Items[0]
	clip, ok := h.Project().CopyClip(item.ID, from)
	if !ok {
		t.Fatal("copy")
	}
	if !h.Remove(item.ID) || !h.Undo() || !h.Redo() || len(h.Project().Items) != 0 {
		t.Fatal("cut history")
	}
	path := filepath.Join(to, "素材.mp4")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	dst := NewHistory(New("目标"))
	id, err := dst.PasteClip(clip, to, 22)
	if err != nil {
		t.Fatal(err)
	}
	p := dst.Project()
	restored, _ := p.Item(id)
	asset, _ := p.Asset(restored.Asset)
	if restored.Start != 22 || restored.Track == 0 || asset.Path != path || restored.Duration != item.Duration {
		t.Fatalf("pasted: %+v %+v", restored, asset)
	}
	if !dst.Undo() || len(dst.Project().Assets) != 0 || !dst.Redo() || len(dst.Project().Items) != 1 {
		t.Fatal("paste history")
	}
}

func TestClipboardTextAndProperties(t *testing.T) {
	h := NewHistory(New("文本"))
	first, ok := h.AddStyledOverlay(TextItem, "源", WordArt[0].Style, 0)
	if !ok {
		t.Fatal("add source")
	}
	second, ok := h.AddOverlay(TextItem, "目标", 0)
	if !ok {
		t.Fatal("add target")
	}
	source, _ := h.Project().Item(first)
	style := source.Appearance()
	style.X = -20
	look := Look{In: Animation{Kind: "typewriter", Frames: 12}, Contrast: 14, Filter: "warm", Strength: 40}
	if !h.SetTypography(first, style, source.Text, look, source.Speed(), source.Type) {
		t.Fatal("style source")
	}
	source, _ = h.Project().Item(first)
	before, _ := h.Project().Item(second)
	if !h.PasteProperties(second, source) {
		t.Fatal("paste properties")
	}
	after, _ := h.Project().Item(second)
	if after.Text != before.Text || after.Type != source.Type || after.Look != look || after.Style != style {
		t.Fatalf("properties = %+v", after)
	}
	if !h.Undo() || !h.Redo() {
		t.Fatal("property history")
	}
	clip, ok := h.Project().CopyClip(first, "")
	if !ok {
		t.Fatal("copy text")
	}
	id, err := h.PasteClip(clip, "", 18)
	if err != nil {
		t.Fatal(err)
	}
	pasted, _ := h.Project().Item(id)
	if pasted.Start != 18 || pasted.Text != "源" || pasted.Type != source.Type {
		t.Fatalf("pasted text = %+v", pasted)
	}
}

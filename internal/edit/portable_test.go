package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableDraftPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "portable.yijian")
	asset := filepath.Join(dir, "素材", "视频.mp4")
	h := NewHistory(New("portable"))
	if err := h.Import(asset, 30); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "素材/视频.mp4") {
		t.Fatalf("draft does not use a portable path: %s", data)
	}
	legacy := strings.ReplaceAll(string(data), "素材/视频.mp4", `素材\\视频.mp4`)
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Assets[0].Path != asset {
		t.Fatalf("loaded path %q, want %q", p.Assets[0].Path, asset)
	}
}

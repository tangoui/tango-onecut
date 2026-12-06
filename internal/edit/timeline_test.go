package edit

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMultiAssetRippleAndGestureHistory(t *testing.T) {
	h := NewHistory(New("two sources"))
	if err := h.Import("first.mp4", 90); err != nil {
		t.Fatal(err)
	}
	if err := h.Import("second.mov", 60); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	if p.Length() != 150 || len(p.Assets) != 2 || len(p.Items) != 2 {
		t.Fatalf("append: %+v", p)
	}
	first, second := p.Items[0], p.Items[1]
	attached, ok := h.Add(first.Asset, 100, 1, 10)
	if !ok || !h.Bind(attached, second.ID) || !h.Trim(first.ID, false, 60) {
		t.Fatal("bound secondary clip or trim failed")
	}
	p = h.Project()
	clip, _ := p.Item(attached)
	if clip.Start != 70 || p.Length() != 120 {
		t.Fatalf("secondary did not follow its anchor: %+v", p)
	}
	if !h.Undo() {
		t.Fatal("no undo")
	}
	clip, _ = h.Project().Item(attached)
	if clip.Start != 100 || h.Project().Length() != 150 {
		t.Fatal("trim should undo in one step")
	}
}

func TestDraftSurvivesInterruptedSaves(t *testing.T) {
	if path := os.Getenv("YIJIAN_CRASH_DRAFT"); path != "" {
		h := NewHistory(New("interrupted saves"))
		if err := h.Import("input.mov", 180); err != nil {
			t.Fatal(err)
		}
		for i := 0; ; i++ {
			p := h.Project()
			if err := Save(path, p); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				if err := os.WriteFile(path+".ready", nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if i%2 == 0 {
				h.Split(60)
			} else {
				h.Undo()
			}
		}
	}
	path := filepath.Join(t.TempDir(), "test.yijian")
	child := exec.Command(os.Args[0], "-test.run=^TestDraftSurvivesInterruptedSaves$")
	child.Env = append(os.Environ(), "YIJIAN_CRASH_DRAFT="+path)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path + ".ready"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not start the save loop")
		}
		time.Sleep(time.Millisecond)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("child exited without interruption")
	}
	p, recovered, err := Load(path)
	if err != nil || p.Length() != 180 || len(p.Items) < 1 || len(p.Items) > 2 {
		t.Fatalf("reopen after SIGKILL: %+v %v %v", p, recovered, err)
	}
	t.Logf("SIGKILL during save loop, reopened %d frames, %d item(s), backup=%v", p.Length(), len(p.Items), recovered)
}

func TestV1MigrationGapAndFreeze(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.yijian")
	data := []byte(`{"version":1,"name":"old","source":"video.mov","sourceFrames":100,"clips":[{"in":10,"out":60},{"in":70,"out":90}]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p, recovered, err := Load(path)
	if err != nil || recovered || p.Version != Version || p.Length() != 70 {
		t.Fatalf("migration: %+v %v %v", p, recovered, err)
	}
	h := NewHistory(p)
	h.SetMagnet(false)
	id := p.Items[1].ID
	if !h.Move(id, 0, 70) {
		t.Fatal("move into gap failed")
	}
	if _, _, ok := h.Project().Sample(60); ok {
		t.Fatal("gap has source")
	}
	if !h.Freeze(id, 75, 30) {
		t.Fatal("freeze failed")
	}
	p = h.Project()
	for _, n := range []int{75, 90, 104} {
		c, source, ok := p.Sample(n)
		if !ok || !c.Frozen || source != 75 {
			t.Fatalf("freeze at %d: %+v %d %v", n, c, source, ok)
		}
	}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	p, _, err = Load(path)
	if err != nil || p.Length() != 120 || len(p.Items) != 4 {
		t.Fatalf("reopen: %+v %v", p, err)
	}
}

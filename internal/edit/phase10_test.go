package edit

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestImportCaptionFormats(t *testing.T) {
	srt := []byte("\xef\xbb\xbf1\r\n00:00:00,500 --> 00:00:01,000\r\n第一行\r\n第二行\r\n")
	lines, err := ParseCaptions(srt, ".srt", 90)
	if err != nil || len(lines) != 1 || lines[0] != (Caption{Start: 15, End: 30, Text: "第一行\n第二行"}) {
		t.Fatalf("SRT: %+v, %v", lines, err)
	}
	lrc := []byte("[ti:test]\n[offset:+100]\n[00:00.40][00:01.40]\xc4\xe3\xba\xc3\n[00:02.00]end\n")
	lines, err = ParseCaptions(lrc, ".lrc", 120)
	if err != nil || len(lines) != 3 || lines[0] != (Caption{Start: 15, End: 45, Text: "你好"}) || lines[2].Start != 63 || lines[2].End != 120 {
		t.Fatalf("LRC: %+v, %v", lines, err)
	}
	for _, input := range []struct{ ext, text string }{
		{".lrc", "[00:99.20]bad"}, {".lrc", "[00:01.00]\x81"},
		{".srt", "1\n00:00:03,000 --> 00:00:02,000\nbad"},
		{".srt", "1\n00:00:00,000 --> 00:00:01,000\n\x00"},
	} {
		if _, err := ParseCaptions([]byte(input.text), input.ext, 120); err == nil {
			t.Fatalf("accepted malformed %s: %q", input.ext, input.text)
		}
	}
}

func TestShiftCaptionsAndVersionEightMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.json")
	data := `{"version":8,"name":"old","assets":[{"id":1,"path":"a.mov","frames":90}],"items":[{"id":2,"asset":1,"track":0,"start":0,"in":0,"duration":90}],"magnet":true,"lanes":1,"nextID":3,"captions":[{"Start":10,"End":30,"Text":"one"},{"Start":60,"End":80,"Text":"two"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(path)
	if err != nil || p.Version != Version || len(p.Captions) != 2 {
		t.Fatalf("migration: %+v, %v", p, err)
	}
	h := NewHistory(p)
	if h.ShiftCaptions(-11) || h.ShiftCaptions(11) || !h.ShiftCaptions(10) || h.Project().Captions[1].End != 90 {
		t.Fatal("shift did not preserve caption lengths and project bounds")
	}
	if !h.Undo() || h.Project().Captions[0].Start != 10 || !h.Redo() || h.Project().Captions[0].Start != 20 {
		t.Fatal("shift did not round-trip through history")
	}
}

func TestExtendPlaybackWindows(t *testing.T) {
	for _, curved := range []bool{false, true} {
		h := NewHistory(New("handles"))
		if err := h.Import(filepath.Join(t.TempDir(), "media.mov"), 200); err != nil {
			t.Fatal(err)
		}
		id := h.Project().Items[0].ID
		if !h.Trim(id, true, 30) || !h.Trim(id, false, 110) || !h.SetReverse(id, true) {
			t.Fatal("set up reversed source window")
		}
		if curved && !h.SetSpeedCurve(id, []SpeedPoint{{0, 50}, {1, 150}}) {
			t.Fatal("set up speed curve")
		}
		if !h.SplitItem(id, 24) {
			t.Fatal("split a retimed clip")
		}
		before := h.Project().Items[1]
		if !h.Trim(before.ID, true, 17) {
			t.Fatal("left extension was rejected")
		}
		if !h.Trim(before.ID, false, before.End()+16) {
			t.Fatal("right extension was rejected")
		}
		after := h.Project().Items[1]
		if after.Duration != before.Duration+16 {
			t.Fatalf("curved=%v: duration %d, wanted %d", curved, after.Duration, before.Duration+16)
		}
		for at := range before.Duration {
			if diff := math.Abs(after.SourcePosition(float64(at+7)) - before.SourcePosition(float64(at))); diff > .02 {
				t.Fatalf("curved=%v: existing sample %d moved by %g source frames", curved, at, diff)
			}
		}
	}
}

func TestAudioEnvelopeAndBeatSnap(t *testing.T) {
	c := Item{Duration: 30, Kind: MusicItem}
	c.Style = c.Appearance()
	c.Style.Gain, c.Style.FadeIn, c.Style.FadeOut = 50, 6, 10
	for at, want := range map[float64]float64{0: 0, 3: .25, 10: .5, 25: .25, 30: 0} {
		if got := c.AudioGain(at, false); got != want {
			t.Fatalf("gain at %g: %g, want %g", at, got, want)
		}
	}
	h := NewHistory(New("beats"))
	if err := h.Import(filepath.Join(t.TempDir(), "music.mov"), 100); err != nil {
		t.Fatal(err)
	}
	if !h.ToggleBeat(42) {
		t.Fatal("failed to add beat")
	}
	p := h.Project()
	if at, ok := p.Snap(p.Items[0].ID, 0, 40, 50, 3); !ok || at != 42 {
		t.Fatalf("beat snap: %d %v", at, ok)
	}
	if !h.Undo() || len(h.Project().Beats) != 0 || !h.Redo() || h.Project().Beats[0] != 42 {
		t.Fatal("beat edit did not round-trip through history")
	}
}

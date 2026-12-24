//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"onecut/internal/core/edit"
)

func TestPlaybackRegions(t *testing.T) {
	for _, custom := range []bool{false, true} {
		top := "toolbar"
		if custom {
			top = "caption"
		}
		t.Run(top, func(t *testing.T) {
			e := NewController()
			defer e.Close()
			e.path = "fixture.onecut"
			e.history = edit.NewHistory(edit.New("fixture"))
			e.Length = 60
			e.PreviewShort = 1080 // control frame delivery independently of the clock
			done := make(chan struct{})
			e.session = &session{in: make(chan request, 1), out: make(chan update, 1), cancel: func() { close(done) }, done: done}
			clock := &testPlayback{}
			e.startPlayback(clock, 0)
			counts := map[string]int{}
			v := &View{Editor: e, CustomCaption: custom, onRegion: func(name string) { counts[name]++ }}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
			defer d.Runner().Close()
			d.Settle()
			for _, key := range []string{top, "library", "player", "inspector", "timeline", "tracks", "preview", "timecode", "playhead"} {
				if counts[key] == 0 {
					t.Fatalf("missing region %s: %v", key, counts)
				}
			}
			check := func(want map[string]int) {
				t.Helper()
				for name, n := range counts {
					if want[name] != n {
						t.Fatalf("unexpected region runs %v, want %v", counts, want)
					}
				}
				for name, n := range want {
					if counts[name] != n {
						t.Fatalf("region %s ran %d times, want %d", name, counts[name], n)
					}
				}
				clear(counts)
			}
			clear(counts)
			for i := 1; i <= 5; i++ {
				clock.samples = int64(i) * frameSamples
				d.Advance(34 * time.Millisecond)
				d.Frame()
				if e.Head != i {
					t.Fatalf("clock at %d, head at %d", i, e.Head)
				}
				check(map[string]int{"preview": 1, "timecode": 1, "playhead": 1})
				img := image.NewRGBA(image.Rect(0, 0, 16, 9))
				img.Pix[0] = uint8(i)
				e.session.out <- update{serial: e.serial, frame: picture{img: img}}
				e.wake()
				d.Frame()
				if e.Picture != img || v.LastDrawnSeq != e.serial {
					t.Fatalf("missing frame %d", i)
				}
				check(map[string]int{"preview": 1})
				d.Frame()
				check(nil)
			}
			e.Pause()
			d.Settle()
			clear(counts)
			clock.samples += frameSamples
			d.Advance(34 * time.Millisecond)
			d.Frame()
			check(nil)
			e.closeDraft()
			d.Frame()
			if counts["drafts"] == 0 || e.Picture != nil || e.PictureSurface != nil {
				t.Fatal("draft close retained the preview")
			}
		})
	}
}

func TestFillerFieldIMEFocusAndHistory(t *testing.T) {
	e := NewController()
	defer e.Close()
	if err := e.NewDraft(filepath.Join(t.TempDir(), "词表.onecut")); err != nil {
		t.Fatal(err)
	}
	v := &View{Editor: e}
	v.fillerVisible().Set(true)
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 790, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Settle()
	n, ok := d.A11yFind(a11y.RoleTextbox, tr("口误词表"))
	if !ok {
		t.Fatal("missing filler textbox")
	}
	id := n.ID
	d.Click(geom.Pt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2))
	d.Compose("nage", 4)
	e.events.frame.Notify()
	d.Frame()
	if v.fillerText().Peek() != "" || e.Project().Fillers != nil {
		t.Fatal("composition committed prematurely")
	}
	if focused := d.A11yFocused(); focused == nil || focused.ID != id {
		t.Fatal("preview update lost focus")
	}
	if active, caret := d.TextInputActive(); !active || caret.H == 0 {
		t.Fatal("missing IME caret")
	}
	d.Type("那个")
	if v.fillerText().Peek() != "那个" || e.Project().Fillers != nil {
		t.Fatal("input did not stay in the dialog draft")
	}
	click(t, d, tr("保存词表"))
	check := func() {
		t.Helper()
		if f := e.Project().Fillers; f == nil || *f != "那个" {
			t.Fatalf("unexpected saved fillers %v", f)
		}
	}
	check()
	e.Undo()
	d.Frame()
	if e.Project().Fillers != nil {
		t.Fatal("undo did not restore default fillers")
	}
	e.Redo()
	d.Frame()
	check()
}

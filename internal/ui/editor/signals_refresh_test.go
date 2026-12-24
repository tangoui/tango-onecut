//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"

	"onecut/internal/core/edit"
)

func refreshFixture(t *testing.T, p edit.Project) *View {
	t.Helper()
	e := NewController()
	t.Cleanup(e.Close)
	e.path = "fixture.onecut"
	e.history = edit.NewHistory(p)
	e.Length = p.Length()
	e.PreviewShort = 1080
	return &View{Editor: e}
}

func mountRefreshFixture(t *testing.T, v *View) *ui.Driver {
	t.Helper()
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1440, Height: 1000, Theme: Theme(), Accessibility: true})
	t.Cleanup(d.Runner().Close)
	d.Frame()
	return d
}

// Driver.Click and Driver.Key settle animations. Inject instead so extra
// frames cannot hide a missed publication.
func clickOnce(d *ui.Driver, pt geom.Point) {
	for _, kind := range []input.PointerKind{input.Move, input.Press, input.Release} {
		d.Inject(input.Pointer{Kind: kind, Pos: pt, Button: input.ButtonLeft})
	}
	d.Frame()
}

func refreshButton(t *testing.T, d *ui.Driver, label string) *a11y.Node {
	t.Helper()
	n, ok := d.A11yFind(a11y.RoleButton, tr(label))
	if !ok {
		t.Fatalf("missing button %q", label)
	}
	return n
}

func pressOnce(t *testing.T, d *ui.Driver, label string) {
	t.Helper()
	b := refreshButton(t, d, label).Bounds
	clickOnce(d, geom.Pt(b.X+b.W/2, b.Y+b.H/2))
}

func TestSingleFramePickColor(t *testing.T) {
	p := edit.New("fixture")
	p.Items = []edit.Item{{ID: 1, Duration: 90}}
	v := refreshFixture(t, p)
	v.Editor.Select(1)
	v.inspectorItem, v.inspectorTab = 1, "抠像"
	d := mountRefreshFixture(t, v)
	pressOnce(t, d, "从画布取色")
	refreshButton(t, d, "取消取色")
	pressOnce(t, d, "取消取色")
	refreshButton(t, d, "从画布取色")
}

func TestSingleFrameVoiceoverStopping(t *testing.T) {
	v := refreshFixture(t, edit.New("fixture"))
	v.libraryTab = libraryAudio
	job := &voiceoverJob{stop: func() {}, done: make(chan struct{})}
	v.Editor.voiceover = job
	t.Cleanup(func() { v.Editor.voiceover = nil })
	d := mountRefreshFixture(t, v)
	if refreshButton(t, d, "结束录音").States.Has(a11y.Disabled) {
		t.Fatal("already disabled")
	}
	pressOnce(t, d, "结束录音")
	if !job.stopping || !refreshButton(t, d, "结束录音").States.Has(a11y.Disabled) {
		t.Fatal("stop button still enabled")
	}
}

func TestSingleFrameSpeechReturn(t *testing.T) {
	v := refreshFixture(t, edit.New("fixture"))
	v.libraryTab, v.aiFocus = libraryAI, aiSpeech
	v.Editor.speechReview = &speechReview{pauseReview: pauseReview{use: []bool{true}}, rows: []speechCandidate{{Text: "嗯"}}}
	d := mountRefreshFixture(t, v)
	pressOnce(t, d, "返回检测设置")
	refreshButton(t, d, "检测口误")
	if _, ok := d.A11yFind(a11y.RoleButton, tr("返回检测设置")); ok {
		t.Fatal("stale review")
	}
}

func TestSingleFrameTimelineSelection(t *testing.T) {
	for _, mode := range []string{"empty", "escape", "lyrics"} {
		t.Run(mode, func(t *testing.T) {
			p := edit.New("fixture")
			p.Lyrics = []edit.Caption{{Start: 0, End: 20, Text: "歌词"}}
			v := refreshFixture(t, p)
			v.captionEdit = &captionEdit{index: -1}
			d := mountRefreshFixture(t, v)
			track := &v.timelineUI
			if mode == "escape" {
				// Focus the timeline without a pointer press that would dismiss the editor.
				n, ok := d.A11yFind(a11y.RoleSlider, tr("播放头"))
				if !ok {
					t.Fatal("missing playhead")
				}
				if err := d.Runner().PerformAction(n.ID, a11y.Focus, ""); err != nil {
					t.Fatal(err)
				}
				d.Frame()
			}
			refreshButton(t, d, "取消编辑")
			if mode == "escape" {
				d.Inject(input.KeyEvent{Key: input.KeyEscape, Down: true})
				d.Frame()
			} else {
				y := track.rect.Y + rulerHeight + laneHeight/2
				if mode == "lyrics" {
					y += laneHeight
				}
				clickOnce(d, geom.Pt(track.x(0)+0.1, y))
			}
			if _, ok := d.A11yFind(a11y.RoleButton, tr("取消编辑")); ok || v.captionEdit != nil {
				t.Fatal("caption editor remained open")
			}
			if mode == "lyrics" {
				refreshButton(t, d, "识别歌词")
			}
		})
	}
}

func TestSingleFrameTimelineEscapeClosesModalFirst(t *testing.T) {
	v := refreshFixture(t, edit.New("fixture"))
	v.captionEdit = &captionEdit{index: -1}
	d := mountRefreshFixture(t, v)
	playhead, ok := d.A11yFind(a11y.RoleSlider, tr("播放头"))
	if !ok {
		t.Fatal("missing playhead")
	}
	if err := d.Runner().PerformAction(playhead.ID, a11y.Focus, ""); err != nil {
		t.Fatal(err)
	}
	d.Frame()
	if focused := d.A11yFocused(); focused == nil || focused.ID != playhead.ID {
		t.Fatal("playhead did not receive focus")
	}

	v.fillerVisible().Set(true)
	d.Frame()
	if _, ok := d.A11yFind(a11y.RoleDialog, tr("编辑口误词表")); !ok {
		t.Fatal("missing filler dialog")
	}
	d.Inject(input.KeyEvent{Key: input.KeyEscape, Down: true})
	d.Frame()
	if v.fillerVisible().Peek() {
		t.Fatal("Escape did not close the filler dialog")
	}
	if v.captionEdit == nil {
		t.Fatal("Escape also dismissed the caption editor")
	}
}

func TestSingleFrameEmptyName(t *testing.T) {
	v := refreshFixture(t, edit.New("原名"))
	d := mountRefreshFixture(t, v)
	n, ok := d.A11yFind(a11y.RoleTextbox, tr("草稿名称"))
	if !ok {
		t.Fatal("missing name")
	}
	b := n.Bounds
	clickOnce(d, geom.Pt(b.X+b.W/2, b.Y+b.H/2))
	d.Inject(input.KeyEvent{Key: input.KeyEnd, Down: true})
	d.Inject(input.KeyEvent{Key: input.KeyHome, Mods: input.ModShift, Down: true})
	d.Inject(input.KeyEvent{Key: input.KeyBackspace, Down: true})
	d.Frame()
	if !v.nameEditing || field(&v.draftName).Peek() != "" {
		t.Fatal("failed to clear name")
	}
	d.Inject(input.KeyEvent{Key: input.KeyEnter, Down: true})
	d.Frame()
	if n, ok := d.A11yFind(a11y.RoleTextbox, tr("草稿名称")); !ok || n.Value != "原名" || v.nameEditing {
		t.Fatalf("name not restored: %+v", n)
	}
}

func TestInspectorPlaybackSubscription(t *testing.T) {
	for _, keyed := range []bool{false, true} {
		label := "boundaries"
		if keyed {
			label = "keyframes"
		}
		t.Run(label, func(t *testing.T) {
			v := refreshFixture(t, edit.New("fixture"))
			e := v.Editor
			id, ok := e.history.AddOverlay(edit.TextItem, "字幕", 2)
			if !ok {
				t.Fatal("overlay fixture")
			}
			if keyed && !e.history.SetKeyframe(id, edit.KeyScale, 1, 125, edit.Linear) {
				t.Fatal("keyframe fixture")
			}
			item, _ := e.Project().Item(id)
			e.Length = item.End() + 10
			e.Select(id)
			clock := &testPlayback{}
			e.startPlayback(clock, 0)
			runs := 0
			v.onRegion = func(name string) {
				if name == "inspector" {
					runs++
				}
			}
			d := mountRefreshFixture(t, v)
			for _, frame := range []int{1, 2, 3, 4, item.End(), item.End() + 1} {
				runs = 0
				clock.samples = int64(frame) * frameSamples
				d.Advance(34 * time.Millisecond)
				d.Frame()
				want := 0
				if keyed || frame == item.Start || frame == item.End() {
					want = 1
				}
				if e.Head != frame || runs != want {
					t.Fatalf("frame %d head %d inspector runs %d, want %d", frame, e.Head, runs, want)
				}
				if keyed && frame == 3 {
					refreshButton(t, d, "删除缩放 %关键帧")
				}
			}
		})
	}
}

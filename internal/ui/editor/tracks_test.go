//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"

	"onecut/internal/core/edit"
)

func TestTrackControlsAndDropsOffscreen(t *testing.T) {
	root := t.TempDir()
	_, a := phaseReport(t)
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, RecentPath: filepath.Join(root, "recent.json")}
	if err := e.NewDraft(filepath.Join(root, "tracks.yijian")); err != nil {
		t.Fatal(err)
	}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1280, Height: 800, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Settle()
	d.DropFiles(v.libraryRect.Center(), a, filepath.Join(root, "unsupported.txt"))
	d.Settle()
	p := e.Project()
	if len(p.Assets) != 1 || len(p.Items) != 0 || !strings.Contains(e.Status, "unsupported.txt") {
		t.Fatalf("library drop: %+v, %s", p, e.Status)
	}
	start := v.assetTargets[p.Assets[0].ID].Center()
	end := geom.Pt(v.timelineUI.x(22), v.timelineUI.rect.Y+rulerHeight+laneHeight/2)
	d.Inject(input.Pointer{Kind: input.Press, Pos: start})
	d.Frame()
	d.Move(end)
	if mark := v.timelineUI.drop; !mark.active || mark.lane != 0 || mark.at != 0 || mark.err != nil {
		t.Fatalf("no magnetic drop marker: %+v", mark)
	}
	d.Inject(input.Pointer{Kind: input.Release, Pos: end})
	d.Settle()
	if len(e.Project().Items) != 1 || e.Project().Items[0].Start != 0 {
		t.Fatal("pointer drop did not place the asset")
	}
	click(t, d, "锁定主轨")
	if !e.Project().Track(0).Locked || e.SelectedID != 0 {
		t.Fatalf("track lock allowed selection: %d", e.SelectedID)
	}
	d.Click(end)
	if e.SelectedID != 0 || !strings.Contains(e.Status, "已锁定") {
		t.Fatalf("locked clip hit: %d %s", e.SelectedID, e.Status)
	}
	d.DropFiles(end, a)
	d.Settle()
	if len(e.Project().Items) != 1 || !strings.Contains(e.Status, "已锁定") {
		t.Fatalf("locked Finder drop: %s", e.Status)
	}
	click(t, d, "解锁主轨")
	click(t, d, "隐藏主轨")
	click(t, d, "静音主轨")
	if state := e.Project().Track(0); !state.Hidden || !state.Muted || state.Locked {
		t.Fatalf("switch state: %+v", state)
	}
	click(t, d, "撤销")
	if e.Project().Track(0).Muted {
		t.Fatal("mute did not undo")
	}
	click(t, d, "重做")
	if !e.Project().Track(0).Muted {
		t.Fatal("mute did not redo")
	}
	e.DropAssets([]edit.Asset{p.Assets[0]}, edit.NewTrack, 12)
	if e.Project().Lanes != 2 {
		t.Fatal("new secondary lane was not added")
	}
}

func TestFinderTimelineCanvasAndHome(t *testing.T) {
	_, video := phaseReport(t)
	media := os.Getenv("YIJIAN_TRACKS_REPORT")
	if media == "" {
		t.Skip("set YIJIAN_TRACKS_REPORT to the track fixture directory")
	}
	audio := filepath.Join(media, "music.wav")
	silent := filepath.Join(media, "silent.mov")
	root := t.TempDir()
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, RecentPath: filepath.Join(root, "recent.json")}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1280, Height: 800, Theme: Theme(), Accessibility: true})
	defer d.Runner().Close()
	d.Settle()
	d.DropFiles(geom.Pt(520, 340), video, audio)
	d.Settle()
	p := e.Project()
	if !strings.HasPrefix(e.DraftPath(), filepath.Join(root, "drafts")+string(filepath.Separator)) ||
		len(p.Items) != 2 || p.Items[1].Kind != edit.MusicItem || p.Items[1].Start != p.Items[0].End() {
		t.Fatalf("home should create a draft and place files in order: %+v %q", p.Items, e.Status)
	}
	e.Undo()
	d.Settle()
	if p := e.Project(); len(p.Items) != 0 || len(p.Assets) != 0 {
		t.Fatal("home drop should undo in one step")
	}
	d.DropFiles(v.canvasRect.Center(), audio)
	d.Settle()
	if p := e.Project(); len(p.Items) != 0 || len(p.Assets) != 1 || !p.Assets[0].Audio {
		t.Fatalf("canvas should only import the asset: %+v", p)
	}
	start := v.assetTargets[e.Project().Assets[0].ID].Center()
	point := func(row int) geom.Point {
		return geom.Pt(v.timelineUI.x(20), v.timelineUI.rect.Y+rulerHeight+laneHeight*float32(row)+15)
	}
	d.Drag(start, point(0))
	if len(e.Project().Items) != 0 || !strings.Contains(e.Status, "不兼容") {
		t.Fatalf("main accepted audio: %s", e.Status)
	}
	d.Drag(start, point(1))
	if p := e.Project(); len(p.Items) != 1 || p.Items[0].Kind != edit.MusicItem || p.Items[0].Track != 1 {
		t.Fatalf("audio pointer drop to new lane: %+v %s", p, e.Status)
	}
	d.FileDragOver(point(0))
	if mark := v.timelineUI.drop; !mark.active || mark.lane != 0 {
		t.Fatalf("Finder hover marker: %+v", mark)
	}
	d.DropFiles(point(0), silent, video)
	d.Settle()
	if p := e.Project(); len(p.Items) != 3 || !p.Assets[1].Silent || p.Items[1].Start != p.Items[0].End() {
		t.Fatalf("Finder timeline drop: %+v %s", p, e.Status)
	}
	e.Undo()
	if p := e.Project(); len(p.Items) != 1 || len(p.Assets) != 1 {
		t.Fatal("Finder import and both placements should undo together")
	}
}

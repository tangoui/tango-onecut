//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"
	"onecut/internal/core/edit"
)

func tracksFixture(t *testing.T) (string, *Controller, *View) {
	t.Helper()
	root := os.Getenv("YIJIAN_TRACKS_REPORT")
	if root == "" {
		t.Skip("set YIJIAN_TRACKS_REPORT to the track fixture directory")
	}
	e := NewController()
	t.Cleanup(e.Close)
	if err := e.NewDraft(filepath.Join(t.TempDir(), "轨道开关与拖放.yijian")); err != nil {
		t.Fatal(err)
	}
	a, err := probeDropped([]string{filepath.Join(root, "main.mov"), filepath.Join(root, "silent.mov"), filepath.Join(root, "music.wav")})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.DropAssets(a[:1], 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.DropAssets(a[1:2], edit.NewTrack, 6); err != nil {
		t.Fatal(err)
	}
	pip, _ := e.Project().Item(e.SelectedID)
	s := pip.Appearance()
	s.X, s.Y, s.Scale = 27, -27, 34
	e.Style(pip.ID, s, "")
	e.Seek(0)
	e.AddOverlay(edit.TextItem, "Track visibility")
	title, _ := e.Project().Item(e.SelectedID)
	style := title.Appearance()
	style.Y = 15
	e.Style(title.ID, style, title.Text)
	if err := e.DropAssets(a[2:], edit.NewTrack, 5); err != nil {
		t.Fatal(err)
	}
	if !e.history.ReplaceCaptions([]edit.Caption{{Start: 11, End: 65, Text: "Caption stays visible"}}) {
		t.Fatal("could not add caption")
	}
	e.edited()
	return root, e, &View{Editor: e}
}

func TestTrackPlaybackAndExport(t *testing.T) {
	root, e, _ := tracksFixture(t)
	ctx := context.Background()
	e.Quality(720)
	// Both snapshots use the actual playback mix and actual exporter.
	var frames [2]map[int]*image.RGBA
	for i, name := range []string{"off", "on"} {
		hidden := name == "off"
		e.SetTrack(1, edit.TrackState{Hidden: hidden})
		e.SetTrack(2, edit.TrackState{Hidden: hidden})
		e.SetTrack(3, edit.TrackState{Muted: hidden})
		d := ui.NewDriver((&View{Editor: e}).Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
		defer d.Runner().Close()
		frames[i] = make(map[int]*image.RGBA)
		for _, n := range []int{15, 29, 40} {
			e.Seek(n)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && e.Picture != nil })
			frames[i][n] = e.Picture
		}
		p := e.Project()
		waitFrame(t, d, e.ReadyToPlay)
		mixed, err := prepareMix(ctx, p, e.audio, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(mixed)
		data, err := os.ReadFile(mixed)
		if err != nil {
			t.Fatal(err)
		}
		pcm := func(hz float64) float64 {
			var sine, cosine float64
			for n := 24000; n < 48000; n++ {
				val := float64(int16(binary.LittleEndian.Uint16(data[4*n:])))
				angle := 2 * math.Pi * hz * float64(n) / 48000
				sine += val * math.Sin(angle)
				cosine += val * math.Cos(angle)
			}
			return 2 * math.Hypot(sine, cosine) / 24000
		}
		main, music := pcm(330), pcm(1230)
		if main < 2000 || (music > 5) == hidden || !hidden && music < 2000 {
			t.Fatalf("%s unexpected playback PCM amplitudes %.1f, %.1f", name, main, music)
		}
		t.Logf("%s playback PCM 330 Hz %.2f, 1230 Hz %.2f", name, main, music)
		out := t.TempDir()
		if os.Getenv("YIJIAN_TRACKS_EVIDENCE") != "" {
			out = filepath.Join(root, "..", "exports")
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
		}
		seen := 0
		if err := exportScene(ctx, p, filepath.Join(out, name+".mp4"), 720, nil, func(n int, img *image.RGBA) {
			if preview, ok := frames[i][n]; ok {
				seen++
				if !bytes.Equal(preview.Pix, img.Pix) {
					t.Errorf("%s frame %d mismatch before encoding", name, n)
				}
			}
		}); err != nil || seen != len(frames[i]) {
			t.Fatalf("%s export sampled %d: %v", name, seen, err)
		}
		savePNG(t, filepath.Join(out, name+"-preview-029.png"), frames[i][29])
	}
	for n, on := range frames[1] {
		off := frames[0][n]
		for _, pt := range []image.Point{{X: 80, Y: 80}, {X: 80, Y: 626}} {
			if off.RGBAAt(pt.X, pt.Y) != on.RGBAAt(pt.X, pt.Y) {
				t.Fatalf("unaffected pixel changed at frame %d, %v", n, pt)
			}
		}
		if off.RGBAAt(970, 166) == on.RGBAAt(970, 166) || bytes.Equal(off.Pix, on.Pix) {
			t.Fatalf("hidden PIP still visible at frame %d", n)
		}
		changedTitle := false
		for y := 435; y < 505; y++ {
			lo, hi := off.PixOffset(400, y), off.PixOffset(880, y)
			changedTitle = changedTitle || !bytes.Equal(off.Pix[lo:hi], on.Pix[lo:hi])
		}
		if !changedTitle {
			t.Fatalf("hidden title did not change its region at frame %d", n)
		}
	}
	e.SetTrack(edit.CaptionTrack, edit.TrackState{Hidden: true})
	e.Seek(29)
	d := ui.NewDriver((&View{Editor: e}).Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
	defer d.Runner().Close()
	waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
	if bytes.Equal(frames[1][29].Pix, e.Picture.Pix) {
		t.Fatal("caption visibility did not affect preview")
	}
}

func TestTrackDragScreenshots(t *testing.T) {
	if os.Getenv("YIJIAN_TRACKS_EVIDENCE") == "" {
		t.Skip("set YIJIAN_TRACKS_EVIDENCE to save track screenshots")
	}
	for _, size := range [][2]int{{1600, 1000}, {1280, 800}} {
		name := fmt.Sprintf("%dx%d", size[0], size[1])
		t.Run(name, func(t *testing.T) {
			root, e, v := tracksFixture(t)
			out := filepath.Join(root, "..", "app", name)
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: float32(size[0]), Height: float32(size[1]), Theme: Theme(), Accessibility: true})
			defer d.Runner().Close()
			e.Seek(20)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && len(e.Visuals) == len(e.Project().Assets) })
			click(t, d, "锁定主轨")
			click(t, d, "隐藏画中画轨 1")
			click(t, d, "静音音频轨 3")
			d.Move(geom.Pt(2, 2))
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			savePNG(t, filepath.Join(out, "switches.png"), d.Settle())
			click(t, d, "解锁主轨")
			start := v.assetTargets[e.Project().Assets[0].ID].Center()
			end := geom.Pt(v.timelineUI.x(49), v.timelineUI.rect.Y+rulerHeight+laneHeight/2)
			d.Inject(input.Pointer{Kind: input.Press, Pos: start})
			d.Frame()
			d.Move(end)
			if mark := v.timelineUI.drop; !mark.active || mark.err != nil || mark.at != 60 {
				t.Fatalf("expected valid insertion at main boundary: %+v", mark)
			}
			savePNG(t, filepath.Join(out, "drop.png"), d.Image())
			d.Inject(input.Pointer{Kind: input.Cancel, Pos: end})
			d.Settle()
		})
	}
}

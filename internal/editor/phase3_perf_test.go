//go:build darwin && cgo

package editor

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"

	"yijian/internal/edit"
)

type testPlayback struct{ samples int64 }

func (c *testPlayback) Position() int64 { return c.samples }
func (c *testPlayback) Close()          {}

func processCPU(t *testing.T) int64 {
	t.Helper()
	var stat syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &stat); err != nil {
		t.Fatal(err)
	}
	return stat.Utime.Nano() + stat.Stime.Nano()
}

func TestPhase3EditorPerformance(t *testing.T) {
	dir := phase3Dir(t)
	if os.Getenv("YIJIAN_PHASE3_PERF") == "" {
		t.Skip("run explicitly with the Tango Metal overlay")
	}
	h := edit.NewHistory(edit.New("1080p30 two-video playback"))
	if err := h.Import(filepath.Join(dir, "source-a.mov"), 270); err != nil {
		t.Fatal(err)
	}
	if err := h.Import(filepath.Join(dir, "source-b.mov"), 180); err != nil {
		t.Fatal(err)
	}
	video := h.Project().Items[1]
	if !h.Move(video.ID, 1, 0) {
		t.Fatal("move PIP")
	}
	style := video.Appearance()
	style.Scale, style.Opacity, style.X, style.Y = 46, 78, 22, -19
	if !h.Style(video.ID, style, "") {
		t.Fatal("PIP styles")
	}
	e := NewController()
	e.SurfacePreview = true
	defer e.Close()
	clock := &testPlayback{}
	e.startAudio = func(string, []int64) (playbackClock, error) { return clock, nil }
	e.PreviewShort = 1080
	v := &View{Editor: e}
	d, fence, closeDriver, backend, err := newDrawDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	if backend != "metal-ui" {
		t.Fatal("expected offscreen Tango Metal")
	}
	e.SetWake(d.Runner().Invalidate)
	e.open("", h.Project())
	d.Frame()
	waitFrame(t, d, func() bool { return e.ReadyToPlay() && e.Picture != nil && e.PictureSeq == e.serial })
	f, err := os.Create(filepath.Join(dir, "editor-perf.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	write := func(row ...string) {
		t.Helper()
		if err := w.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	write("run", "frame", "latency_ns", "late", "render_ns", "tango_ns", "ready")
	var missed int
	const runs, frames = 3, 180
	for run := range runs {
		clock.samples = 0
		e.Seek(0)
		waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
		click(t, d, "播放")
		waitFrame(t, d, func() bool { return e.play != nil })
		if err := fence(); err != nil {
			t.Fatal(err)
		}
		cpu, start := processCPU(t), time.Now()
		drops := 0
		for frame := range frames {
			target := start.Add(time.Duration(frame) * time.Second / 30)
			boundary := start.Add(time.Duration(frame+1) * time.Second / 30)
			time.Sleep(time.Until(target))
			if !time.Now().Before(boundary) {
				drops++
				write(fmt.Sprint(run+1), fmt.Sprint(frame), "0", "true", "0", "0", "false")
				continue
			}
			clock.samples = int64(frame) * frameSamples
			// Poll the same controller used by the window without repeatedly
			// repainting an unchanged frame while it waits for decoding.
			for {
				e.Poll()
				if e.Head == frame && e.PictureSeq == e.serial || !time.Now().Before(boundary) {
					break
				}
				time.Sleep(250 * time.Microsecond)
			}
			ready := e.Head == frame && e.PictureSeq == e.serial
			var render, tango time.Duration
			if ready {
				render = e.PictureWork
				present := time.Now()
				d.Frame()
				if err := fence(); err != nil {
					t.Fatal(err)
				}
				tango = time.Since(present)
			}
			late := !ready || time.Now().After(boundary)
			if late {
				drops++
			}
			write(fmt.Sprint(run+1), fmt.Sprint(frame), fmt.Sprint(time.Since(target).Nanoseconds()), fmt.Sprint(late),
				fmt.Sprint(render.Nanoseconds()), fmt.Sprint(tango.Nanoseconds()), fmt.Sprint(ready))
		}
		time.Sleep(time.Until(start.Add(frames * time.Second / 30)))
		elapsed := time.Since(start)
		used := processCPU(t) - cpu
		missed += drops
		t.Logf("run %d: dropped %d/%d, CPU %.2f%%, wall %.3fs", run+1, drops, frames, 100*float64(used)/float64(elapsed), elapsed.Seconds())
		e.Pause()
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	t.Logf("product editor full-quality 1920x1080 two video layers: %d/%d missed", missed, runs*frames)
}

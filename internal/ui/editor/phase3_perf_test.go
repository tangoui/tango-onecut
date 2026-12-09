//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type testPlayback struct {
	samples int64
	origin  time.Time
}

func (c *testPlayback) Position() int64 { return c.samples }
func (c *testPlayback) Close()          {}
func (c *testPlayback) TracePosition() (int64, time.Time) {
	if c.origin.IsZero() {
		return c.samples, time.Now()
	}
	return c.samples, c.origin.Add(time.Duration(c.samples) * time.Second / engine.SampleRate)
}

type offscreenFrameTiming struct {
	wake, prepared, drawn, finished time.Duration
	worker                          time.Duration
	ready                           bool
}

func (f offscreenFrameTiming) row(run, frame int, budget time.Duration) ([]string, bool) {
	var stage string
	var prepareWait, draw, completion time.Duration
	if f.wake < budget {
		prepareWait = f.prepared - f.wake
	}
	if f.ready {
		draw, completion = f.drawn-f.prepared, f.finished-f.drawn
	}
	switch {
	case f.wake >= budget:
		stage = "wake"
	case !f.ready || f.prepared > budget:
		stage = "prepare"
	case f.drawn > budget:
		stage = "draw"
	case f.finished > budget:
		stage = "completion"
	}
	late := stage != ""
	return []string{
		strconv.Itoa(run), strconv.Itoa(frame), strconv.FormatInt(f.finished.Nanoseconds(), 10),
		strconv.FormatBool(late), strconv.FormatInt(f.worker.Nanoseconds(), 10),
		strconv.FormatInt((draw + completion).Nanoseconds(), 10), strconv.FormatBool(f.ready),
		strconv.FormatInt(f.wake.Nanoseconds(), 10), strconv.FormatInt(prepareWait.Nanoseconds(), 10),
		strconv.FormatInt(draw.Nanoseconds(), 10), strconv.FormatInt(completion.Nanoseconds(), 10), stage,
	}, late
}

func TestOffscreenFrameTiming(t *testing.T) {
	const budget = 33 * time.Millisecond
	for _, tc := range []struct {
		name, phase                     string
		wake, prepared, drawn, finished time.Duration
		ready                           bool
	}{
		{"late wake", "wake", 35, 0, 0, 35, false},
		{"missing frame", "prepare", 1, 34, 0, 34, false},
		{"ready after deadline", "prepare", 1, 34, 36, 37, true},
		{"late draw", "draw", 1, 25, 34, 36, true},
		{"late completion", "completion", 1, 20, 30, 34, true},
		{"on time", "", 1, 20, 30, 33, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := offscreenFrameTiming{
				wake: tc.wake * time.Millisecond, prepared: tc.prepared * time.Millisecond,
				drawn: tc.drawn * time.Millisecond, finished: tc.finished * time.Millisecond,
				ready: tc.ready,
			}
			row, late := frame.row(1, 0, budget)
			wantLatency := strconv.FormatInt((tc.finished * time.Millisecond).Nanoseconds(), 10)
			if late != (tc.phase != "") || row[2] != wantLatency || row[3] != strconv.FormatBool(late) || row[11] != tc.phase {
				t.Fatalf("CSV row = %v, want latency %s and phase %q", row, wantLatency, tc.phase)
			}
			if tc.ready && row[5] != strconv.FormatInt(((tc.finished-tc.prepared)*time.Millisecond).Nanoseconds(), 10) {
				t.Fatalf("legacy Tango duration = %s", row[5])
			}
		})
	}
}

func performanceProject(t *testing.T, dir string) *edit.History {
	t.Helper()
	h := edit.NewHistory(edit.New("1080p30 two-video playback"))
	if err := h.Import(filepath.Join(dir, "source-a.mov"), 270); err != nil {
		t.Fatal(err)
	}
	pipPath := filepath.Join(dir, "source-b.mov")
	phase8 := os.Getenv("YIJIAN_PHASE8_GREEN")
	if phase8 != "" {
		pipPath = phase8
	}
	if err := h.Import(pipPath, 180); err != nil {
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
	phase10 := os.Getenv("YIJIAN_PHASE10_PERF") == "1"
	phase11 := os.Getenv("YIJIAN_PHASE11_PERF") == "1"
	if phase11 {
		if !h.SetRatio(edit.Tall) || !h.SetBackground(h.Project().Items[0].ID, edit.CanvasBackground{Mode: edit.BackgroundBlur, Blur: 65}, false) {
			t.Fatal("phase 11 performance scene")
		}
	}
	if phase10 {
		grade := phase10Grades(phase10Cube(t))["combined"]
		if !h.SetGrade(h.Project().Items[0].ID, grade) || !h.SetDenoise(video.ID, 70) {
			t.Fatal("phase 10 performance scene")
		}
	}
	if phase8 != "" {
		first := h.Project().Items[0]
		mask := edit.DefaultMask("circle")
		mask.Width, mask.Height, mask.Feather = 140, 130, 12
		chroma := edit.Chroma{Enabled: true, Color: 0x00ff00, Strength: 30, Smooth: 20, Spill: 55}
		if !h.SetCutouts(first.ID, mask, edit.Chroma{}) || !h.SetCutouts(video.ID, edit.Mask{}, chroma) ||
			!h.SetKeyframe(video.ID, edit.KeyX, 0, -20, edit.EaseInOut) || !h.SetKeyframe(video.ID, edit.KeyX, 179, 20, edit.Linear) {
			t.Fatal("phase 8 performance scene")
		}
	}
	effects := os.Getenv("YIJIAN_EFFECTS_PERF") == "1"
	textOverlays := os.Getenv("YIJIAN_TEXT_PERF") == "1"
	if effects {
		p := h.Project()
		first := p.Items[0]
		if !h.Trim(first.ID, false, 120) {
			t.Fatal("trim for transition")
		}
		next, ok := h.Add(first.Asset, 120, 0, 150)
		if !ok || !h.SetTransition(next, 45, "push") {
			t.Fatal("set performance transition")
		}
		for _, kind := range []string{"fringe", "grain"} {
			id, ok := h.AddEffect(kind, 0)
			if !ok || !h.SetEffect(id, 180, 65) {
				t.Fatalf("set performance effect %s", kind)
			}
		}
	}
	if textOverlays {
		for i, preset := range edit.WordArt[:5] {
			style := edit.Style{Scale: 59, Opacity: 93, Saturation: 100, Gain: 100, X: -28 + i*14, Y: -24 + i*9}
			for at := 0; at < 180; at += 90 {
				id, ok := h.AddStyledOverlay(edit.TextItem, preset.Text, preset.Style, at)
				if !ok || !h.SetTypography(id, style, preset.Text,
					edit.Look{Loop: edit.Animation{Kind: []string{"fade", "zoom", "swing", "bounce", "blink"}[i], Frames: 22}},
					100, preset.Style) {
					t.Fatalf("set performance text %s at %d", preset.ID, at)
				}
			}
		}
		if !h.ReplaceCaptions([]edit.Caption{{Start: 0, End: 180, Text: "样式字幕 · 1080p30",
			Style: edit.CaptionStyle{Text: edit.WordArt[4].Style, Y: 37}}}) {
			t.Fatal("performance caption")
		}
	}
	return h
}

func TestPhase3EditorPerformance(t *testing.T) {
	dir := phase3Dir(t)
	if os.Getenv("YIJIAN_PHASE3_PERF") == "" {
		t.Skip("set YIJIAN_PHASE3_PERF to measure 1080p playback")
	}
	h := performanceProject(t, dir)
	effects := os.Getenv("YIJIAN_EFFECTS_PERF") == "1"
	textOverlays := os.Getenv("YIJIAN_TEXT_PERF") == "1"
	phase8 := os.Getenv("YIJIAN_PHASE8_GREEN")
	phase10 := os.Getenv("YIJIAN_PHASE10_PERF") == "1"
	phase11 := os.Getenv("YIJIAN_PHASE11_PERF") == "1"
	e := NewController()
	e.SurfacePreview = runtime.GOOS == "darwin"
	e.EnablePlaybackTrace(os.Getenv("ONECUT_PLAYBACK_TRACE"))
	defer e.Close()
	clock := &testPlayback{}
	e.startAudio = func(string, []int64) (playbackClock, error) { return clock, nil }
	short := 1080
	perfFile := "editor-perf.csv"
	if os.Getenv("YIJIAN_PHASE3_PERF") == "proxy" {
		short = 360
		perfFile = "editor-proxy-perf.csv"
	}
	if effects {
		perfFile = "effects-" + perfFile
	}
	if textOverlays {
		perfFile = "styled-" + perfFile
	}
	if phase8 != "" {
		perfFile = "phase8-" + perfFile
	}
	if phase10 {
		perfFile = "phase10-" + perfFile
	}
	if phase11 {
		perfFile = "phase11-blur-" + perfFile
	}
	if os.Getenv("YIJIAN_PHASE3_PERF") == "pixels" {
		checkPerformancePixels(t, h.Project(), dir, effects)
		return
	}
	e.PreviewShort = short
	v := &View{Editor: e}
	d, fence, closeDriver, backend, err := newDrawDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	if e.SurfacePreview && backend != "metal-ui" {
		t.Fatal("expected offscreen Tango Metal")
	}
	t.Logf("presentation backend: %s", backend)
	readback := os.Getenv("ONECUT_OFFSCREEN_READBACK") != "0"
	t.Logf("per-frame completion/readback: %t", readback)
	tangoStage := "offscreen_render"
	if readback {
		tangoStage = "present_readback"
		if backend == "metal-ui" {
			tangoStage = "present_completion"
		}
	}
	if backend == "d3d11-video" || backend == "gl-video" {
		e.EnableWindowPreview()
	}
	e.SetWake(d.Runner().Invalidate)
	e.open(filepath.Join(t.TempDir(), "performance.yijian"), h.Project())
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("editor status=%q length=%d audio=%d/%d picture=%d/%d drawn=%d", e.Status, e.Length,
				len(e.audio), len(usedAudio(e.Project())), e.PictureSeq, e.serial, v.LastDrawnSeq)
		}
	})
	d.Frame()
	waitFrame(t, d, func() bool {
		return e.ReadyToPlay() && (e.Picture != nil || e.PictureSurface != nil) &&
			e.PictureSeq == e.serial && v.LastDrawnSeq == e.serial
	})
	if e.windowPreview != nil {
		path := e.previewPath.Load()
		if path == nil || strings.HasPrefix(*path, "CPU") {
			t.Fatalf("window video fell back: %s", e.Status)
		}
		t.Logf("composition backend: %s", *path)
	}
	if short == 360 {
		waitFrame(t, d, func() bool { return len(e.proxies) == 2 })
	}
	f, err := os.Create(filepath.Join(dir, perfFile))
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
	write("run", "frame", "latency_ns", "late", "render_ns", "tango_ns", "ready",
		"wake_lateness_ns", "prepare_wait_ns", "tango_draw_ns", "completion_ns", "late_stage")
	var missed int
	const runs, frames = 3, 180
	for run := range runs {
		clock.samples = 0
		clock.origin = time.Time{}
		e.Seek(0)
		waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
		e.PlayPause()
		waitFrame(t, d, func() bool { return e.play != nil })
		if err := fence(); err != nil {
			t.Fatal(err)
		}
		cpu, start := processCPU(t), time.Now()
		clock.origin = start
		drops := 0
		for frame := range frames {
			target := start.Add(time.Duration(frame) * time.Second / 30)
			boundary := start.Add(time.Duration(frame+1) * time.Second / 30)
			time.Sleep(time.Until(target))
			timing := offscreenFrameTiming{wake: time.Since(target)}
			budget := boundary.Sub(target)
			if timing.wake >= budget {
				drops++
				timing.finished = timing.wake
				row, _ := timing.row(run+1, frame, budget)
				write(row...)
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
			timing.prepared = time.Since(target)
			timing.ready = e.Head == frame && e.PictureSeq == e.serial
			timing.finished = timing.prepared
			if timing.ready {
				timing.worker = e.PictureWork
				d.Frame()
				timing.drawn = time.Since(target)
				timing.finished = timing.drawn
				if readback {
					if err := fence(); err != nil {
						t.Fatal(err)
					}
					timing.finished = time.Since(target)
				}
				engine.PreviewDuration(tangoStage, timing.finished-timing.prepared)
			}
			row, late := timing.row(run+1, frame, budget)
			if late {
				drops++
			}
			write(row...)
		}
		time.Sleep(time.Until(start.Add(frames * time.Second / 30)))
		elapsed := time.Since(start)
		used := processCPU(t) - cpu
		missed += drops
		t.Logf("run %d: dropped %d/%d, CPU %.2f%%, wall %.3fs", run+1, drops, frames, 100*float64(used)/float64(elapsed), elapsed.Seconds())
		clock.samples = frames * frameSamples
		e.Pause()
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	width, height := h.Project().Ratio.Dimensions(short)
	t.Logf("product editor %dx%d two video layers: %d/%d missed", width, height, missed, runs*frames)
}

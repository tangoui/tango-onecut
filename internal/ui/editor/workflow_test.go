//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"

	"onecut/internal/core/edit"
)

func TestExportSafety(t *testing.T) {
	project := edit.New("test")
	h := edit.NewHistory(project)
	if err := h.Import("missing.mp4", 30); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "result.mp4")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Export(ctx, h.Project(), dst, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if err := Export(context.Background(), h.Project(), dst, nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	if err := os.WriteFile(dst, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Export(context.Background(), h.Project(), dst, nil); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing destination: %v", err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "keep me" {
		t.Fatalf("existing destination modified: %q, %v", data, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected temporary output: %v, %v", files, err)
	}
}

func phaseReport(t *testing.T) (string, string) {
	t.Helper()
	dir := os.Getenv("YIJIAN_PHASE1_REPORT")
	if dir == "" {
		t.Skip("set YIJIAN_PHASE1_REPORT to the generated fixture directory")
	}
	return dir, filepath.Join(dir, "source-with-audio.mov")
}

func click(t *testing.T, d *ui.Driver, name string) {
	t.Helper()
	if err := d.ClickLabel(name); err != nil {
		t.Fatal(err)
	}
}

func waitFrame(t *testing.T, d *ui.Driver, predicate func() bool) {
	t.Helper()
	end := time.Now().Add(20 * time.Second)
	var lastFrame time.Time
	for !predicate() {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for editor")
		}
		// Give media workers time to run between frames. Poll at a lower rate
		// for tests that drive controller state without a runner wake callback.
		if d.NeedsFrame() || time.Since(lastFrame) >= 250*time.Millisecond {
			d.Frame()
			lastFrame = time.Now()
		}
		time.Sleep(time.Millisecond)
	}
}

func waitForExportEncoder(t *testing.T, d *ui.Driver) {
	t.Helper()
	waitFrame(t, d, func() bool {
		_, ok := d.A11yFind(a11y.RoleCombobox, "导出编码")
		return ok
	})
}

func seekUI(t *testing.T, d *ui.Driver, at int) {
	t.Helper()
	if err := d.A11yPerform(a11y.RoleSlider, "播放头", a11y.SetValue, strconv.Itoa(at)); err != nil {
		t.Fatal(err)
	}
}

func TestNativeDraftWorkflow(t *testing.T) {
	report, source := phaseReport(t)
	dir, err := os.MkdirTemp(report, "workflow-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("evidence: %s", dir)
	p := filepath.Join(dir, "rough-cut.yijian")
	mp4 := filepath.Join(dir, "rough-cut.mp4")
	editor := NewController()
	defer editor.Close()
	clock := &silentClock{}
	editor.startAudio = func(path string, ranges []int64) (playbackClock, error) {
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		if !slices.Equal(ranges, []int64{59 * frameSamples, frameSamples, 120 * frameSamples, 150 * frameSamples}) {
			t.Fatalf("playback sound ranges at cut = %v", ranges)
		}
		return clock, nil
	}
	v := &View{Editor: editor, Pick: func(op FileAction) (string, error) {
		switch op {
		case NewDraft, OpenDraft:
			return p, nil
		case ImportVideo:
			return source, nil
		case ExportVideo:
			return mp4, nil
		default:
			return "", nil
		}
	}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})
	editor.SetWake(d.Runner().Invalidate)
	d.Frame()
	click(t, d, "新建草稿")
	click(t, d, "导入视频")
	if editor.Length != 270 {
		t.Fatalf("import length %d, status %s", editor.Length, editor.Status)
	}
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == editor.serial && editor.ReadyToPlay() })
	if !editor.ReadyToPlay() {
		t.Fatal("audio prep missing")
	}

	n, ok := d.A11yFind(a11y.RoleSlider, "播放头")
	if !ok {
		t.Fatal("no draggable playhead")
	}
	start := geom.Pt(v.timelineUI.x(0)+1, n.Bounds.Y+10)
	end := geom.Pt(v.timelineUI.x(90), start.Y)
	d.Drag(start, end)
	if editor.Head < 50 || editor.Head > 125 {
		t.Fatalf("drag did not move playhead: %d", editor.Head)
	}
	seekUI(t, d, 60)
	click(t, d, "分割")
	seekUI(t, d, 120)
	click(t, d, "分割")
	seekUI(t, d, 100)
	click(t, d, "删除")
	if editor.Length != 210 {
		t.Fatalf("ripple length: %d", editor.Length)
	}
	click(t, d, "撤销")
	if editor.Length != 270 {
		t.Fatal("undo did not restore clip")
	}
	click(t, d, "重做")
	click(t, d, "保存")
	click(t, d, "首页")
	click(t, d, "打开草稿")
	if editor.Length != 210 || len(editor.Project().Clips) != 2 {
		t.Fatalf("reopen: %+v", editor.Project())
	}
	seekUI(t, d, 59)
	click(t, d, "下一帧")
	if editor.Head != 60 {
		t.Fatalf("next frame at cut: %d", editor.Head)
	}
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == editor.serial })
	if editor.PicturePTS != 4_000_000 {
		t.Fatalf("frame after cut maps to source at %d us", editor.PicturePTS)
	}
	click(t, d, "上一帧")
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == editor.serial })
	if editor.Head != 59 || editor.PicturePTS != 1_966_667 {
		t.Fatalf("frame before cut: %d %d", editor.Head, editor.PicturePTS)
	}
	waitFrame(t, d, editor.ReadyToPlay)
	click(t, d, "播放")
	if !editor.Playing() {
		t.Fatalf("play button: %s", editor.Status)
	}
	clock.position = frameSamples
	d.Runner().Invalidate()
	waitFrame(t, d, func() bool { return editor.Head == 60 && v.LastDrawnSeq == editor.serial })
	if editor.PicturePTS != 4_000_000 {
		t.Fatalf("playback after cut: %d us", editor.PicturePTS)
	}
	click(t, d, "暂停")
	if editor.Playing() || !clock.closed {
		t.Fatal("pause did not stop audio clock")
	}
	seekUI(t, d, 90)
	waitFrame(t, d, func() bool { return v.LastDrawnSeq == editor.serial })
	if v.Stage.W < 200 || v.Stage.H < 100 {
		t.Fatalf("invalid preview drawing: %+v", v.Stage)
	}
	file, err := os.Create(filepath.Join(dir, "editor-offscreen.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, d.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	click(t, d, "导出")
	waitForExportEncoder(t, d)
	click(t, d, "选择保存位置")
	waitFrame(t, d, func() bool { return !editor.Exporting() })
	if !strings.HasPrefix(editor.Status, "已导出") {
		t.Fatalf("export: %s", editor.Status)
	}
	if info, err := os.Stat(mp4); err != nil || info.Size() < 100000 {
		t.Fatalf("exported file: %v %v", info, err)
	}
}

type silentClock struct {
	position int64
	closed   bool
}

func (c *silentClock) Position() int64 { return c.position }
func (c *silentClock) Close()          { c.closed = true }

func TestExportCancelRaceAndWriteFailure(t *testing.T) {
	_, source := phaseReport(t)
	h := edit.NewHistory(edit.New("export safety"))
	if err := h.Import(source, 270); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	absent := filepath.Join(dir, "missing", "out.mp4")
	if err := Export(context.Background(), h.Project(), absent, nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid destination: %v", err)
	}
	path := filepath.Join(dir, "out.mp4")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := Export(ctx, h.Project(), path, func(float64) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel during encoding: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("cancel left artifacts: %v %v", files, err)
	}
	h.Split(12)
	h.Delete(1)
	var created bool
	if err := Export(context.Background(), h.Project(), path, func(float64) {
		if !created {
			created = true
			if err := os.WriteFile(path, []byte("concurrent creator"), 0o600); err != nil {
				t.Error(err)
			}
		}
	}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("concurrent destination: %v", err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "concurrent creator" {
		t.Fatalf("concurrent destination was replaced: %q %v", content, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("failure left artifacts: %v %v", files, err)
	}
}

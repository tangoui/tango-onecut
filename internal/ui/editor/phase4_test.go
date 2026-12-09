//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"

	"onecut/internal/core/edit"
)

func phase4Dir(t *testing.T) string {
	t.Helper()
	d := os.Getenv("YIJIAN_PHASE4_REPORT")
	if d == "" {
		t.Skip("set YIJIAN_PHASE4_REPORT")
	}
	t.Setenv("YIJIAN_AI_CACHE", filepath.Join(d, "cache"))
	return d
}

func readyAI(t *testing.T, e *Controller, d *ui.Driver) time.Duration {
	t.Helper()
	now := time.Now()
	deadline := now.Add(5 * time.Minute)
	for e.aiJob != nil {
		time.Sleep(10 * time.Millisecond)
		e.Poll()
		if time.Now().After(deadline) {
			t.Fatalf("AI timed out: %s", e.aiStatus)
		}
	}
	if d != nil {
		d.Frame()
	}
	return time.Since(now)
}

func pressCheckbox(t *testing.T, d *ui.Driver, label string) {
	t.Helper()
	n, ok := d.A11yFind(a11y.RoleCheckbox, label)
	if !ok {
		t.Fatalf("checkbox %q absent\n%s", label, d.AccessibilityTree().Dump())
	}
	d.Click(geom.Pt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2))
}

func writeTextEvidence(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPhase4SilenceAndCaptions(t *testing.T) {
	root := phase4Dir(t)
	dir, err := os.MkdirTemp(root, "speech-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("evidence: %s", dir)
	draft, video, srtPath := filepath.Join(dir, "draft.yijian"), filepath.Join(root, "english.mp4"), filepath.Join(dir, "captions.srt")
	e := NewController()
	defer e.Close()
	var audition []int64
	clock := &silentClock{}
	e.startAudio = func(_ string, spans []int64) (playbackClock, error) {
		audition = slices.Clone(spans)
		return clock, nil
	}
	v := &View{Editor: e, Pick: func(action FileAction) (string, error) {
		switch action {
		case NewDraft, OpenDraft:
			return draft, nil
		case ImportVideo:
			return video, nil
		case ExportSubtitles:
			return srtPath, nil
		}
		return "", nil
	}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 820, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	click(t, d, "新建草稿")
	click(t, d, "导入视频")
	waitFrame(t, d, func() bool { return e.ReadyToPlay() && e.Picture != nil })
	click(t, d, "本地 AI")
	click(t, d, "新建字幕")
	act(t, d, a11y.RoleTextbox, "字幕正文", a11y.SetValue, "测试字幕 / subtitle")
	click(t, d, "保存字幕")
	if len(e.Project().Captions) != 1 {
		t.Fatalf("manual caption missing: %s", e.aiStatus)
	}
	click(t, d, "编辑字幕 1")
	act(t, d, a11y.RoleTextbox, "字幕正文", a11y.SetValue, "已编辑 / edited")
	click(t, d, "保存字幕")
	click(t, d, "导出 SRT")
	b, err := os.ReadFile(srtPath)
	if err != nil || !strings.Contains(string(b), "00:00:00,000 --> 00:00:03,000\n已编辑 / edited") {
		t.Fatalf("SRT: %q %v", b, err)
	}
	p := e.Project()
	click(t, d, "停顿工具")
	click(t, d, "检测停顿")
	elapsed := readyAI(t, e, d)
	r := e.pauseReview
	if r == nil || len(r.candidates) != 1 {
		t.Fatalf("expected only the long interior pause: %v, %s", r, e.aiStatus)
	}
	cue := r.candidates[0]
	if !reflect.DeepEqual(e.Project(), p) || r.use[0] || cue.Start < 75 || cue.End > p.Length()-30 {
		t.Fatalf("unsafe pause result %+v", r)
	}
	click(t, d, "试听 1")
	if len(audition) != 2 || audition[0] != int64(cue.Start-5)*frameSamples ||
		audition[1] != int64(cue.End-cue.Start+10)*frameSamples {
		t.Fatalf("audition spans %v", audition)
	}
	click(t, d, "停止试听")
	if !clock.closed {
		t.Fatal("audition not stopped")
	}
	pressCheckbox(t, d, timecode(cue.Start)+" – "+timecode(cue.End))
	savePNG(t, filepath.Join(dir, "pauses.png"), d.Frame())
	click(t, d, "确认剪除已勾选停顿")
	if e.Length != p.Length()-(cue.End-cue.Start) {
		t.Fatalf("pause not removed: %s", e.aiStatus)
	}
	click(t, d, "关闭 AI 面板")
	click(t, d, "撤销")
	if !reflect.DeepEqual(e.Project(), p) {
		t.Fatal("undo did not restore audio and captions")
	}
	click(t, d, "首页")
	click(t, d, "打开草稿")
	if !reflect.DeepEqual(e.Project(), p) {
		t.Fatal("reopened draft diverged")
	}
	writeTextEvidence(t, filepath.Join(dir, "silence.txt"), fmt.Sprintf("duration_frames=%d candidate=%+v analysis=%s audition_pcm_frames=%v\n", p.Length(), cue, elapsed, audition))
	t.Logf("RMS %.3fs, retained only the long internal pause %+v", elapsed.Seconds(), cue)
}

func TestPhase4MatteWorkflow(t *testing.T) {
	root := phase4Dir(t)
	dir, err := os.MkdirTemp(root, "matte-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("evidence: %s", dir)
	t.Setenv("YIJIAN_AI_CACHE", filepath.Join(dir, "cache"))
	draft, out := filepath.Join(dir, "draft.yijian"), filepath.Join(dir, "composite.mp4")
	person, bg := filepath.Join(root, "person.mp4"), filepath.Join(root, "background.mp4")
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, Pick: func(op FileAction) (string, error) {
		switch op {
		case NewDraft, OpenDraft:
			return draft, nil
		case ExportVideo:
			return out, nil
		}
		return "", nil
	}, PickVideos: func() ([]string, error) { return []string{bg, person}, nil }}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 820, Theme: Theme(), Accessibility: true})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	click(t, d, "新建草稿")
	click(t, d, "导入视频")
	click(t, d, "增轨")
	item := e.Project().Items[1]
	x := func(n int) float32 { return v.timelineUI.x(n) }
	y := v.timelineUI.rect.Y + rulerHeight + laneHeight/2
	d.Drag(geom.Pt(x(item.Start+20), y), geom.Pt(x(20), y+laneHeight))
	click(t, d, "本地 AI")
	click(t, d, "抠像工具")
	click(t, d, "人像抠像")
	elapsed := readyAI(t, e, d)
	got, _ := e.Project().Item(item.ID)
	if got.Matte.Key == "" {
		t.Fatalf("Vision: %s", e.aiStatus)
	}
	click(t, d, "关闭 AI 面板")
	// The inspector's strength control is an ordinary undoable edit.
	click(t, d, "遮罩参数")
	act(t, d, a11y.RoleSpinButton, "抠像强度 %", a11y.SetValue, "92")
	click(t, d, "应用遮罩")
	got, _ = e.Project().Item(item.ID)
	if got.Matte.Strength != 92 {
		t.Fatalf("matte parameter did not commit: %+v", got.Matte)
	}
	click(t, d, "撤销")
	got, _ = e.Project().Item(item.ID)
	if got.Matte.Strength != 100 {
		t.Fatalf("matte parameter undo: %+v", got.Matte)
	}
	click(t, d, "首页")
	click(t, d, "打开草稿")
	selectOption(t, d, "预览画质", "全画质")
	frames := []int{0, 15, 29, 44, 59, 75, 89}
	digests := make(map[int][32]byte)
	for _, n := range frames {
		seekUI(t, d, n)
		waitFrame(t, d, func() bool { return e.Picture != nil && e.PictureSeq == e.serial })
		digests[n] = sha256.Sum256(e.Picture.Pix)
		savePNG(t, filepath.Join(dir, fmt.Sprintf("frame-%03d.png", n)), e.Picture)
	}
	savePNG(t, filepath.Join(dir, "editor.png"), d.Frame())
	seen := 0
	e.exportObserve = func(n int, im *image.RGBA) {
		if want, ok := digests[n]; ok {
			seen++
			if sha256.Sum256(im.Pix) != want {
				t.Errorf("matte mismatch at frame %d", n)
			}
		}
	}
	click(t, d, "导出")
	click(t, d, "选择保存位置")
	deadline := time.Now().Add(90 * time.Second)
	for e.Exporting() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		e.Poll()
	}
	if _, err := os.Stat(out); err != nil || seen != len(frames) {
		t.Fatalf("export: %v, %d compared, %s", err, seen, e.Status)
	}
	cache, err := openMatte(person, got.Matte.Key)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.file.Close()
	var lines strings.Builder
	lines.WriteString("frame,pts_us,foreground_fraction,mean_delta,soft_fraction\n")
	var previous []byte
	for i, pts := range cache.pts {
		mask, err := cache.mask(pts)
		if err != nil {
			t.Fatal(err)
		}
		var fg, soft, delta int
		for j, value := range mask {
			if value >= 128 {
				fg++
			}
			if value > 20 && value < 235 {
				soft++
			}
			if previous != nil {
				n := int(value) - int(previous[j])
				delta += max(n, -n)
			}
		}
		fraction := float64(fg) / float64(len(mask))
		if fraction < .04 || fraction > .75 {
			t.Fatalf("frame %d foreground %.3f", i, fraction)
		}
		fmt.Fprintf(&lines, "%d,%d,%.6f,%.6f,%.6f\n", i, pts, fraction, float64(delta)/255/float64(len(mask)), float64(soft)/float64(len(mask)))
		previous = mask
	}
	writeTextEvidence(t, filepath.Join(dir, "mask.csv"), lines.String())
	t.Logf("Vision %d PTS-indexed frames in %s, %d composed frames bit-identical", len(cache.pts), elapsed, seen)
}

func TestPhase4JobCancellationAndStaleDraft(t *testing.T) {
	e := NewController()
	defer e.Close()
	e.history = edit.NewHistory(edit.New("before"))
	e.startLocal(aiMatte, 0, func(ctx context.Context, _ func(float64), _ func()) localResult {
		<-ctx.Done()
		return localResult{err: ctx.Err()}
	})
	now := time.Now()
	e.stopAI()
	readyAI(t, e, nil)
	if e.aiStatus != "任务已取消" {
		t.Fatalf("cancel: %s", e.aiStatus)
	}
	t.Logf("cancellation signal to completion %s", time.Since(now))
	e.startLocal(aiSubtitle, 10, func(context.Context, func(float64), func()) localResult {
		return localResult{captions: []edit.Caption{{Start: 0, End: 1, Text: "obsolete"}}}
	})
	<-e.aiJob.done
	e.history = edit.NewHistory(edit.New("after"))
	e.pollAI()
	if len(e.Project().Captions) != 0 || e.aiStatus != "草稿已变化，请重试" {
		t.Fatal("result crossed drafts")
	}
}

func TestPhase4CancelRealVision(t *testing.T) {
	root := phase4Dir(t)
	d, err := os.MkdirTemp(root, "cancel-vision-")
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(d, "cache")
	t.Setenv("YIJIAN_AI_CACHE", cache)
	e := NewController()
	defer e.Close()
	if err = e.NewDraft(filepath.Join(d, "draft.yijian")); err != nil {
		t.Fatal(err)
	}
	if err = e.Import(filepath.Join(root, "person.mp4")); err != nil {
		t.Fatal(err)
	}
	e.runAI(aiMatte, "en-US")
	deadline := time.Now().Add(20 * time.Second)
	job := e.aiJob
	for job.progress.Load() == 0 && time.Now().Before(deadline) {
		select {
		case <-job.done:
			t.Fatalf("Vision ended before cancellation: %v", job.result.err)
		default:
		}
		time.Sleep(time.Millisecond)
	}
	if job.progress.Load() == 0 {
		t.Fatal("Vision never processed a frame")
	}
	now := time.Now()
	e.stopAI()
	<-job.done
	e.Poll()
	if e.aiStatus != "任务已取消" {
		t.Fatalf("cancel: %s", e.aiStatus)
	}
	files, err := os.ReadDir(cache)
	if err != nil || len(files) > 0 {
		t.Fatalf("cancel left temporary masks: %v %v", files, err)
	}
	if e.Project().Items[0].Matte.Key != "" {
		t.Fatal("cancel committed to draft")
	}
	t.Logf("in-flight Vision cancellation %.2f ms", float64(time.Since(now))/float64(time.Millisecond))
}

func TestLocalManifestRejectsCorruption(t *testing.T) {
	p := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	m := modelFile{Path: p, Bytes: 1, SHA256: strings.Repeat("0", 64)}
	if err := m.verify(context.Background()); err == nil {
		t.Fatal("corrupt model was accepted")
	}
	if err := atomicAIWrite(p, []byte("replacement"), true); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite %v", err)
	}
}

func TestPhase4RealWhisper(t *testing.T) {
	root := phase4Dir(t)
	manifest := os.Getenv("YIJIAN_PHASE4_MODEL")
	if manifest == "" {
		t.Skip("set verified Whisper manifest")
	}
	for _, language := range []struct{ name, locale string }{{"english", "en-US"}, {"chinese", "zh-CN"}} {
		t.Run(language.name, func(t *testing.T) {
			path := filepath.Join(root, language.name+".mp4")
			dir, err := os.MkdirTemp(root, "asr-"+language.name+"-")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("evidence: %s", dir)
			draft, srtPath := filepath.Join(dir, "draft.yijian"), filepath.Join(dir, "captions.srt")
			e := NewController()
			defer e.Close()
			v := &View{Editor: e, Pick: func(a FileAction) (string, error) {
				switch a {
				case NewDraft, OpenDraft:
					return draft, nil
				case ImportVideo:
					return path, nil
				case ImportSpeechModel:
					return manifest, nil
				case ExportSubtitles:
					return srtPath, nil
				}
				return "", nil
			}, aiLocale: language.locale}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 820, Theme: Theme(), Accessibility: true})
			e.SetWake(d.Runner().Invalidate)
			d.Frame()
			click(t, d, "新建草稿")
			click(t, d, "导入视频")
			click(t, d, "本地 AI")
			click(t, d, "资源工具")
			click(t, d, "导入模型清单")
			readyAI(t, e, d)
			if e.aiModel == nil {
				t.Fatalf("model: %s", e.aiStatus)
			}
			click(t, d, "字幕工具")
			click(t, d, "识别字幕")
			elapsed := readyAI(t, e, d)
			lines := e.Project().Captions
			if len(lines) == 0 {
				t.Fatalf("ASR: %s", e.aiStatus)
			}
			click(t, d, "导出 SRT")
			b, err := os.ReadFile(srtPath)
			if err != nil || string(b) != string(srt(lines)) {
				t.Fatalf("SRT: %v %q", err, b)
			}
			click(t, d, "关闭 AI 面板")
			click(t, d, "撤销")
			if len(e.Project().Captions) != 0 {
				t.Fatal("undo generated captions")
			}
			click(t, d, "重做")
			click(t, d, "首页")
			click(t, d, "打开草稿")
			if !slices.Equal(e.Project().Captions, lines) {
				t.Fatal("generated captions did not reopen")
			}
			savePNG(t, filepath.Join(dir, "editor.png"), d.Frame())
			data, err := json.MarshalIndent(struct {
				Caption   []edit.Caption
				ElapsedMS int64
			}{lines, elapsed.Milliseconds()}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			writeTextEvidence(t, filepath.Join(dir, "recognition.json"), string(data))
			t.Logf("%s %d captions in %.3fs", language.locale, len(lines), elapsed.Seconds())
		})
	}
}

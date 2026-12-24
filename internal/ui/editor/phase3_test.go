//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/a11y"
	"github.com/tangoui/tango/ui/geom"

	"onecut/internal/core/edit"
)

func phase3Dir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("YIJIAN_PHASE3_REPORT")
	if dir == "" {
		t.Skip("YIJIAN_PHASE3_REPORT is unset")
	}
	return dir
}

func act(t *testing.T, d *ui.Driver, role a11y.Role, label string, action a11y.Action, arg string) {
	t.Helper()
	if err := d.A11yPerform(role, label, action, arg); err != nil {
		t.Fatalf("%s: %v\n%s", label, err, d.AccessibilityTree().Dump())
	}
}

func selectOption(t *testing.T, d *ui.Driver, label, option string) {
	t.Helper()
	n, ok := d.A11yFind(a11y.RoleCombobox, label)
	if !ok {
		t.Fatalf("missing combobox %s", label)
	}
	d.Click(geom.Pt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2))
	n, ok = d.A11yFind(a11y.RoleOption, option)
	if !ok {
		t.Fatalf("missing select option %s\n%s", option, d.AccessibilityTree().Dump())
	}
	d.Click(geom.Pt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2))
}

func savePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("png %v %v", err, closeErr)
	}
}

func TestPhase3NativeComposition(t *testing.T) {
	report := phase3Dir(t)
	for _, ratio := range []edit.Ratio{edit.Wide, edit.Tall} {
		t.Run(string(ratio), func(t *testing.T) {
			slug := "wide"
			if ratio == edit.Tall {
				slug = "tall"
			}
			dir, err := os.MkdirTemp(report, slug+"-")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("evidence: %s", dir)
			draft, out := filepath.Join(dir, "draft.yijian"), filepath.Join(dir, "export.mp4")
			e := NewController()
			defer e.Close()
			v := &View{Editor: e, Pick: func(action FileAction) (string, error) {
				switch action {
				case NewDraft, OpenDraft:
					return draft, nil
				case ExportVideo:
					return out, nil
				case ImportMusic:
					return filepath.Join(report, "music.wav"), nil
				}
				return "", nil
			}, PickVideos: func() ([]string, error) {
				return []string{filepath.Join(report, "source-a.mov"), filepath.Join(report, "source-b.mov")}, nil
			}}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 800, Theme: Theme(), Accessibility: true})

			d.Frame()
			click(t, d, "新建草稿")
			click(t, d, "导入视频")
			if ratio == edit.Tall {
				selectOption(t, d, "画幅", string(ratio))
			}
			p := e.Project()
			a, b := p.Items[0], p.Items[1]
			x := func(n int) float32 { return v.timelineUI.x(n) }
			y := func(lane int) float32 { return v.timelineUI.rect.Y + rulerHeight + laneHeight*(float32(lane)+.5) }
			d.Drag(geom.Pt(x(a.End())-3, y(0)), geom.Pt(x(120)-3, y(0)))
			seekUI(t, d, 125)
			click(t, d, "叠化")
			act(t, d, a11y.RoleSpinButton, "叠化帧数", a11y.SetValue, "24")
			click(t, d, "应用")
			if edge, ok := e.Project().Transition(b.ID); !ok || edge.Frames != 24 {
				t.Fatalf("dissolve %+v", edge)
			}
			click(t, d, "增轨")
			click(t, d, "添加到主轨")
			p = e.Project()
			pip := p.Items[len(p.Items)-1]
			d.Drag(geom.Pt(x(pip.Start+22), y(0)), geom.Pt(x(62), y(1)))
			moved, _ := e.Project().Item(pip.ID)
			if moved.Track != 1 {
				t.Fatalf("PIP was not moved to second track %+v", moved)
			}
			seekUI(t, d, 130)
			d.Click(geom.Pt(x(128), y(1)))
			act(t, d, a11y.RoleSpinButton, "缩放 %", a11y.SetValue, "38")
			act(t, d, a11y.RoleSpinButton, "透明度 %", a11y.SetValue, "72")
			click(t, d, "调节")
			act(t, d, a11y.RoleSpinButton, "亮度", a11y.SetValue, "12")
			selectOption(t, d, "滤镜", "暖色")
			act(t, d, a11y.RoleButton, "音频", a11y.Press, "")
			click(t, d, "静音")
			click(t, d, "应用")
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial && !v.canvasBox.Empty() })
			start := v.canvasBox.Center()
			d.Drag(start, geom.Pt(start.X+v.Stage.W*.22, start.Y-v.Stage.H*.18))
			moved, _ = e.Project().Item(pip.ID)
			if s := moved.Appearance(); s.Scale != 38 || s.Opacity != 72 || moved.Look.Filter != "warm" || !s.Mute || s.X < 20 {
				t.Fatalf("PIP effects %+v", s)
			}
			corner := geom.Pt(v.canvasBox.Right()-4, v.canvasBox.Bottom()-4)
			d.Drag(corner, geom.Pt(corner.X+14, corner.Y+10))
			resized, _ := e.Project().Item(pip.ID)
			if resized.Appearance().Scale <= moved.Appearance().Scale {
				t.Fatal("canvas resize did not change scale")
			}
			click(t, d, "撤销")
			got, _ := e.Project().Item(pip.ID)
			if got.Appearance() != moved.Appearance() {
				t.Fatal("one undo did not restore canvas transform")
			}
			click(t, d, "重做")
			seekUI(t, d, 120)
			click(t, d, "文本")
			click(t, d, "文字")
			title := e.SelectedID
			act(t, d, a11y.RoleTextbox, "文字内容", a11y.SetValue, "本地剪辑 / OneCut")
			act(t, d, a11y.RoleSpinButton, "透明度 %", a11y.SetValue, "65")
			click(t, d, "应用")
			textItem, _ := e.Project().Item(title)
			if textItem.Text != "本地剪辑 / OneCut" || textItem.Appearance().Opacity != 65 {
				t.Fatalf("title: %+v", textItem)
			}
			click(t, d, "贴纸分类")
			click(t, d, "添加星形")
			sticker := e.SelectedID
			selectOption(t, d, "贴纸形状", "心形")
			act(t, d, a11y.RoleSpinButton, "透明度 %", a11y.SetValue, "55")
			click(t, d, "应用")
			click(t, d, "音频分类")
			click(t, d, "导入配乐")
			music := e.SelectedID
			for name, value := range map[string]string{"音量 %": "50", "淡入帧数": "12", "淡出帧数": "12"} {
				act(t, d, a11y.RoleSpinButton, name, a11y.SetValue, value)
			}
			click(t, d, "应用")
			p = e.Project()
			if len(p.Scene(130)) != 6 {
				t.Fatalf("expected two dissolve inputs, PIP, title, sticker and music: %+v", p.Scene(130))
			}
			click(t, d, "首页")
			click(t, d, "打开草稿")
			p = e.Project()
			st, _ := p.Item(sticker)
			mu, _ := p.Item(music)
			if st.Text != "heart" || st.Appearance().Opacity != 55 || mu.Appearance().Gain != 50 || mu.Appearance().FadeIn != 12 {
				t.Fatalf("reopen did not retain styles: %+v %+v", st, mu)
			}
			selectOption(t, d, "预览画质", "全画质")
			requests := []int{118, 119, 120, 121, 131, 143, 144, 150, 181, 210}
			evidence := make(map[int][32]byte)
			for _, n := range requests {
				seekUI(t, d, n)
				waitFrame(t, d, func() bool {
					return e.PictureSeq == e.serial && e.Picture != nil && min(e.Picture.Rect.Dx(), e.Picture.Rect.Dy()) == 1080
				})
				evidence[n] = sha256.Sum256(e.Picture.Pix)
				savePNG(t, filepath.Join(dir, fmt.Sprintf("frame-%03d.png", n)), e.Picture)
			}
			if evidence[120] == evidence[131] || evidence[131] == evidence[143] {
				t.Fatal("dissolve content is constant")
			}
			seekUI(t, d, 131)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			savePNG(t, filepath.Join(dir, "editor.png"), d.Image())
			seen := 0
			e.exportObserve = func(n int, img *image.RGBA) {
				if expected, ok := evidence[n]; ok {
					seen++
					if got := sha256.Sum256(img.Pix); got != expected {
						t.Errorf("pre-encode frame %d differs from preview", n)
					}
				}
			}
			click(t, d, "导出")
			waitForExportEncoder(t, d)
			click(t, d, "选择保存位置")
			deadline := time.Now().Add(90 * time.Second)
			for e.Exporting() && time.Now().Before(deadline) {
				time.Sleep(30 * time.Millisecond)
				e.Poll()
			}
			if e.Exporting() {
				t.Fatal("native export timed out")
			}
			if _, err := os.Stat(out); err != nil {
				t.Fatalf("native export %s: %v", e.Status, err)
			}
			if seen != len(evidence) {
				t.Fatalf("pre-encode comparison %d", seen)
			}
			t.Logf("%d full-quality frames byte-identical before encoding", seen)
		})
	}
}

func TestPhase3CanvasSizesAndLongSync(t *testing.T) {
	dir := phase3Dir(t)
	if os.Getenv("YIJIAN_PHASE3_LONG") == "" {
		t.Skip("run long sync explicitly")
	}
	source := filepath.Join(dir, "sync-source.mp4")
	for _, r := range []edit.Ratio{edit.Wide, edit.Tall, edit.Square, edit.Classic} {
		h := edit.NewHistory(edit.New("canvas formats"))
		if err := h.Import(source, 5400); err != nil {
			t.Fatal(err)
		}
		id := h.Project().Items[0].ID
		h.Trim(id, false, 12)
		h.SetRatio(r)
		for _, short := range []int{720, 1080} {
			path := filepath.Join(dir, fmt.Sprintf("format-%s-%d.mp4", strings.ReplaceAll(string(r), ":", "x"), short))
			_ = os.Remove(path)
			if err := exportScene(context.Background(), h.Project(), path, short, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	h := edit.NewHistory(edit.New("180 second audio sync"))
	if err := h.Import(source, 5400); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sync-180s.mp4")
	_ = os.Remove(path)
	now := time.Now()
	if err := exportScene(context.Background(), h.Project(), path, 720, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("three-minute export wall time %s", time.Since(now))
}

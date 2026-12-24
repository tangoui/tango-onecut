//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"onecut/internal/core/edit"
)

func TestCaptionStatusFollowsHistory(t *testing.T) {
	e := NewController()
	defer e.Close()
	e.path = filepath.Join(t.TempDir(), "captions.yijian")
	e.history = edit.NewHistory(edit.New("captions"))
	if err := e.history.Import(filepath.Join(t.TempDir(), "fixture.mp4"), 90); err != nil {
		t.Fatal(err)
	}
	if !e.history.ReplaceCaptions([]edit.Caption{{Start: 0, End: 30, Text: "字幕"}}) {
		t.Fatal("could not add caption")
	}
	e.aiStatus = "已添加 1 条字幕"
	e.Undo()
	if len(e.Project().Captions) != 0 || e.aiStatus != "当前草稿无字幕" {
		t.Fatalf("undo: captions=%v, status=%q", e.Project().Captions, e.aiStatus)
	}
	e.Redo()
	if len(e.Project().Captions) != 1 || e.aiStatus != "当前草稿有 1 条字幕" {
		t.Fatalf("redo: captions=%v, status=%q", e.Project().Captions, e.aiStatus)
	}
}

func TestPrototypeParityScreenshots(t *testing.T) {
	out, fixtures := os.Getenv("YIJIAN_PARITY_REPORT"), os.Getenv("YIJIAN_PARITY_FIXTURES")
	if out == "" || fixtures == "" {
		t.Skip("set YIJIAN_PARITY_REPORT and YIJIAN_PARITY_FIXTURES to render screenshots")
	}
	for _, size := range [][2]int{{1600, 1000}, {1280, 800}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			folder := filepath.Join(out, "app", t.Name()[len("TestPrototypeParityScreenshots/"):])
			if err := os.MkdirAll(folder, 0755); err != nil {
				t.Fatal(err)
			}
			e := NewController()
			defer e.Close()
			path := filepath.Join(t.TempDir(), "周末海边 Vlog.yijian")
			v := &View{Editor: e, Pick: func(action FileAction) (string, error) {
				if action == NewDraft || action == OpenDraft {
					return path, nil
				}
				return "", nil
			}, PickVideos: func() ([]string, error) {
				return []string{filepath.Join(fixtures, "person.mp4"), filepath.Join(fixtures, "english.mp4")}, nil
			}}
			d := ui.NewDriver(v.Page, ui.DriverOptions{Width: float32(size[0]), Height: float32(size[1]), Theme: Theme(), Accessibility: true})

			capture := func(state string) {
				t.Helper()
				d.Move(geom.Pt(2, 2))
				image := d.Frame()
				if image.Bounds().Dx() != size[0] || image.Bounds().Dy() != size[1] {
					t.Fatalf("rendered %+v at %+v", state, image.Bounds())
				}
				savePNG(t, filepath.Join(folder, state+".png"), image)
			}
			d.Frame()
			click(t, d, "新建草稿")
			capture("empty")
			click(t, d, "导入视频")
			waitFrame(t, d, func() bool { return len(e.Visuals) == 2 && e.ReadyToPlay() && e.Picture != nil })
			e.Select(0)
			capture("imported")
			click(t, d, "首页")
			capture("home")
			click(t, d, "打开 周末海边 Vlog")
			waitFrame(t, d, func() bool { return e.ReadyToPlay() && e.Picture != nil })
			e.Seek(40)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			capture("clip")
			click(t, d, "文本")
			click(t, d, "文字")
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			capture("text")
			click(t, d, "贴纸分类")
			click(t, d, "添加星形")
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			capture("sticker")
			caption := edit.Caption{Start: 20, End: 82, Text: "周末，去海边"}
			e.replaceCaptions([]edit.Caption{caption})
			v.setLibrary(libraryAI)
			v.selectCaption(0, caption)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			capture("caption")
			v.captionEdit = nil
			e.Seek(40)
			if manifest := os.Getenv("YIJIAN_PHASE4_MODEL"); manifest != "" {
				model, err := loadSpeechModel(context.Background(), manifest)
				if err != nil {
					t.Fatal(err)
				}
				e.aiModel = model
				e.events.ai.Notify()
			}
			capture("ai")
			click(t, d, "资源工具")
			capture("ai-model")
			click(t, d, "关闭 AI 面板")
			click(t, d, "导出")
			capture("export")
			field(&v.exportOpen).Set(false)
			e.Ratio(edit.Tall)
			e.Select(0)
			waitFrame(t, d, func() bool { return e.PictureSeq == e.serial })
			capture("portrait")
		})
	}
}

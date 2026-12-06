//go:build darwin && cgo

package editor

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tangoui/tango/ui"
	"yijian/internal/edit"
)

func pollCandidate(c *Controller, pending func() bool) error {
	deadline := time.Now().Add(100 * time.Second)
	for pending() {
		c.Poll()
		if time.Now().After(deadline) {
			return errors.New("candidate workflow timed out")
		}
		time.Sleep(12 * time.Millisecond)
	}
	return nil
}

// VerifyLocalCandidate exercises the real controller, media and view without
// opening a native window or starting audio hardware.
func VerifyLocalCandidate(fixtures, work, writeFailure string) error {
	contents, err := bundleContents()
	if err != nil {
		return err
	}
	if _, err := trustedEngine(context.Background(), contents); err != nil {
		return err
	}
	if err := os.Mkdir(work, 0700); err != nil {
		return err
	}
	paths := map[string]string{}
	for _, n := range []string{"english.mp4", "person.mp4", "music.wav"} {
		input, err := os.ReadFile(filepath.Join(fixtures, n))
		if err != nil {
			return err
		}
		paths[n] = filepath.Join(work, n)
		if err := os.WriteFile(paths[n], input, 0600); err != nil {
			return err
		}
	}
	draft := filepath.Join(work, "candidate.yijian")
	output := filepath.Join(work, "candidate.mp4")
	e := NewController()
	defer e.Close()
	v := &View{Editor: e, Pick: func(action FileAction) (string, error) {
		switch action {
		case NewDraft, OpenDraft:
			return draft, nil
		case ImportVideo:
			return paths["english.mp4"], nil
		default:
			return "", nil
		}
	}}
	d := ui.NewDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 820, Theme: Theme()})
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	for _, button := range []string{"新建草稿", "导入视频"} {
		if err := d.ClickLabel(button); err != nil {
			return err
		}
	}
	if len(e.Project().Items) != 1 {
		return fmt.Errorf("import failed: %s", e.Status)
	}
	e.runAI(aiSubtitle, "en-US")
	if err := pollCandidate(e, func() bool { return e.aiJob != nil }); err != nil {
		return err
	}
	if len(e.Project().Captions) == 0 {
		return fmt.Errorf("subtitle failed: %s", e.aiStatus)
	}
	fmt.Printf("subtitle: %d cues using bundled Whisper\n", len(e.Project().Captions))

	e.runAI(aiSilence, "en-US")
	if err := pollCandidate(e, func() bool { return e.aiJob != nil }); err != nil {
		return err
	}
	if e.pauseReview == nil || len(e.pauseReview.candidates) == 0 {
		return fmt.Errorf("silence: %s", e.aiStatus)
	}
	e.pauseReview.use[0] = true
	length := e.Length
	e.applyPauses()
	if e.Length >= length {
		return errors.New("did not cut pause")
	}
	fmt.Printf("pause review: confirmed, %d frames removed\n", length-e.Length)
	e.Seek(22)
	items := len(e.Project().Items)
	e.Split()
	if len(e.Project().Items) != items+1 {
		return errors.New("split did not create a clip")
	}
	e.Undo()
	if len(e.Project().Items) != items {
		return errors.New("undo did not restore split")
	}
	if err := e.Import(paths["person.mp4"]); err != nil {
		return err
	}
	list := e.Project().Items
	portrait := list[len(list)-1]
	e.MoveClip(portrait.ID, 1, 0)
	actual, _ := e.Project().Item(portrait.ID)
	if actual.Track != 1 {
		return fmt.Errorf("portrait track: %s", e.Status)
	}
	e.Select(portrait.ID)
	e.runAI(aiMatte, "en-US")
	if err := pollCandidate(e, func() bool { return e.aiJob != nil }); err != nil {
		return err
	}
	actual, _ = e.Project().Item(portrait.ID)
	if actual.Matte.Key == "" {
		return fmt.Errorf("matte failed: %s", e.aiStatus)
	}
	style := actual.Appearance()
	style.Scale, style.X, style.Y = 55, 22, -13
	e.Style(portrait.ID, style, "")
	e.Seek(0)
	if err := e.AddMusic(paths["music.wav"]); err != nil {
		return err
	}
	music, _ := e.Project().Item(e.SelectedID)
	musicStyle := music.Appearance()
	musicStyle.Gain = 30
	e.Style(music.ID, musicStyle, "")
	fmt.Println("editing: vision matte, second video lane and mixed soundtrack")

	if err := e.OpenDraft(draft); err != nil {
		return err
	}
	if len(e.Project().Captions) == 0 {
		return errors.New("reopen lost captions")
	}
	first := e.Project().Assets[0]
	relocated := filepath.Join(work, "relocated.mp4")
	if err := os.Rename(first.Path, relocated); err != nil {
		return err
	}
	if err := e.OpenDraft(draft); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("missing source: %v", err)
	}
	if err := e.Relink(first.ID, relocated); err != nil {
		return err
	}
	fmt.Println("reopen and missing-source relink passed")

	// Exercise the previous generation after a truncated project write.
	if err := e.Save(); err != nil {
		return err
	}
	if err := os.WriteFile(draft, nil, 0600); err != nil {
		return err
	}
	if err := e.OpenDraft(draft); err != nil || !strings.Contains(e.Status, "恢复") {
		return fmt.Errorf("backup recovery: %v %s", err, e.Status)
	}
	if err := e.Save(); err != nil {
		return err
	}
	if err := e.exportCaptions(filepath.Join(work, "captions.srt")); err != nil {
		return err
	}
	e.Seek(20)
	if err := pollCandidate(e, func() bool { return e.Picture == nil || e.PictureSeq != e.serial }); err != nil {
		return err
	}
	im := d.Frame()
	f, err := os.Create(filepath.Join(work, "editor-offscreen.png"))
	if err != nil {
		return err
	}
	if err := errors.Join(png.Encode(f, im), f.Close()); err != nil {
		return err
	}

	if writeFailure == "" {
		writeFailure = filepath.Join(relocated, "write-failure.mp4")
	}
	fail := Export(context.Background(), e.Project(), writeFailure, nil)
	if fail == nil {
		return errors.New("write failure case unexpectedly exported")
	}
	if _, err := os.Stat(writeFailure); err == nil {
		return errors.New("failed export published output")
	}
	fmt.Printf("isolated write failure rejected: %v\n", fail)
	e.StartExport(output)
	e.CancelExport()
	if err := pollCandidate(e, e.Exporting); err != nil {
		return err
	}
	if _, err := os.Stat(output); err == nil || !strings.Contains(e.Status, "取消") {
		return fmt.Errorf("cancel: %s", e.Status)
	}
	e.StartExport(output)
	if err := pollCandidate(e, e.Exporting); err != nil {
		return err
	}
	if file, err := os.Stat(output); err != nil || file.Size() == 0 {
		return fmt.Errorf("retry failed: %s", e.Status)
	}
	if err := Export(context.Background(), e.Project(), output, nil); !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("overwrite check: %v", err)
	}
	fmt.Printf("backup recovery, cancellation, retry, no-overwrite passed, %d timeline frames\n", e.Length)
	return nil
}

func VerifySaveLoop(path string) error {
	if err := edit.Create(path, edit.New("First complete draft")); err != nil {
		return err
	}
	if err := edit.Save(path, edit.New("Previous generation")); err != nil {
		return err
	}
	fmt.Println("save-loop-ready")
	for {
		for _, name := range []string{"First complete draft", "Previous generation"} {
			if err := edit.Save(path, edit.New(name)); err != nil {
				return err
			}
		}
	}
}

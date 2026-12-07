//go:build cgo && (darwin || windows || (linux && !android))

package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tangoui/tango"
	"github.com/tangoui/tango/i18n"
	"github.com/tangoui/tango/sys/dialog"
	"github.com/tangoui/tango/sys/shell"
	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/uihost"

	"onecut/internal/apptext"
	"onecut/internal/edit"
	"onecut/internal/editor"
)

const (
	appName = editor.AppName
	appID   = "com.onecut.desktop"
)

func draftFileOptions(parent *tango.Surface, action editor.FileAction, filename string) dialog.FileOptions {
	opts := dialog.FileOptions{Parent: parent}
	filter := dialog.FileFilter{Name: appName + apptext.Text(" 草稿"), Patterns: []string{"*" + edit.DraftExtension}}
	switch action {
	case editor.NewDraft:
		opts.Title = apptext.Text("新建 ") + filter.Name
		opts.Filename = apptext.Text("未命名") + edit.DraftExtension
		opts.CanCreateDirs = true
	case editor.SaveDraftAs:
		opts.Title = apptext.Text("另存为 ") + filter.Name
		opts.Filename = filename
		opts.CanCreateDirs = true
	default:
		opts.Title = apptext.Text("打开 ") + filter.Name
		filter.Patterns = append(filter.Patterns, "*"+edit.LegacyDraftExtension)
	}
	opts.Filters = []dialog.FileFilter{filter}
	return opts
}

func mediaOpenResult(paths []string, err error) ([]string, error) {
	if errors.Is(err, dialog.ErrCanceled) {
		return nil, nil
	}
	if err == nil && len(paths) == 0 {
		err = apptext.Error("未收到文件，请打开文件夹并选择要导入的文件")
	}
	return paths, err
}

func pickFile(app *tango.App, surface *tango.Surface, filename string, action editor.FileAction) (string, error) {
	opts := dialog.FileOptions{Parent: surface}
	var path string
	var err error
	switch action {
	case editor.NewDraft, editor.SaveDraftAs:
		opts = draftFileOptions(surface, action, filename)
		path, err = dialog.Save(app, opts)
		if path != "" && !strings.EqualFold(filepath.Ext(path), edit.DraftExtension) {
			path += edit.DraftExtension
		}
	case editor.OpenDraft, editor.ImportVideo, editor.RelinkVideo:
		if action == editor.OpenDraft {
			opts = draftFileOptions(surface, action, filename)
		} else {
			opts.Title = apptext.Text("导入带声音的视频")
			if action == editor.RelinkVideo {
				opts.Title = apptext.Text("重定位素材")
			}
			opts.Filters = []dialog.FileFilter{{Name: "视频", Patterns: []string{"*.mp4", "*.mov"}}}
		}
		var paths []string
		paths, err = dialog.Open(app, opts)
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ExportVideo:
		extension := strings.ToLower(filepath.Ext(filename))
		if extension == "" {
			extension = ".mp4"
		}
		label := strings.ToUpper(extension[1:])
		opts.Title = apptext.Text("导出 ") + label
		opts.Filename = filename
		opts.CanCreateDirs = true
		opts.Filters = []dialog.FileFilter{{Name: label, Patterns: []string{"*" + extension}}}
		path, err = dialog.Save(app, opts)
		if path != "" && !strings.EqualFold(filepath.Ext(path), extension) {
			path += extension
		}
	case editor.ImportSticker, editor.RelinkSticker:
		opts.Title = apptext.Text("导入贴纸")
		if action == editor.RelinkSticker {
			opts.Title = apptext.Text("重定位贴纸")
		}
		opts.Filters = []dialog.FileFilter{{Name: "图片与动图", Patterns: []string{"*.png", "*.gif", "*.apng", "*.webp"}}}
		var paths []string
		paths, err = dialog.Open(app, opts)
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ImportBackgroundImage, editor.ImportCoverImage:
		opts.Title = apptext.Text("导入背景图片")
		if action == editor.ImportCoverImage {
			opts.Title = apptext.Text("导入封面图片")
		}
		opts.Filters = []dialog.FileFilter{{Name: "图片", Patterns: []string{"*.jpg", "*.jpeg", "*.png"}}}
		paths, openErr := dialog.Open(app, opts)
		paths, err = mediaOpenResult(paths, openErr)
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ImportMusic:
		opts.Title = apptext.Text("导入配乐")
		opts.Filters = []dialog.FileFilter{{Name: "音频", Patterns: []string{"*.wav", "*.mp3", "*.m4a", "*.aac"}}}
		var paths []string
		paths, err = dialog.Open(app, opts)
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ImportGradeLUT:
		opts.Title = apptext.Text("导入 3D LUT")
		opts.Filters = []dialog.FileFilter{{Name: "3D LUT", Patterns: []string{"*.cube"}}}
		paths, openErr := dialog.Open(app, opts)
		err = openErr
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ImportSubtitles:
		opts.Title = apptext.Text("导入字幕")
		opts.Filters = []dialog.FileFilter{{Name: "字幕与歌词", Patterns: []string{"*.srt", "*.lrc"}}}
		paths, openErr := dialog.Open(app, opts)
		err = openErr
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ImportSpeechModel:
		opts.Title = apptext.Text("导入 Whisper 模型清单")
		opts.Filters = []dialog.FileFilter{{Name: "JSON 模型清单", Patterns: []string{"*.json"}}}
		var paths []string
		paths, err = dialog.Open(app, opts)
		if len(paths) > 0 {
			path = paths[0]
		}
	case editor.ExportSubtitles:
		opts.Title = apptext.Text("导出 SRT")
		opts.Filename = filename
		opts.Filters = []dialog.FileFilter{{Name: "SubRip 字幕", Patterns: []string{"*.srt"}}}
		path, err = dialog.Save(app, opts)
		if path != "" && !strings.HasSuffix(strings.ToLower(path), ".srt") {
			path += ".srt"
		}
	}
	if errors.Is(err, dialog.ErrCanceled) {
		return "", nil
	}
	if path == "" && (action == editor.ImportVideo || action == editor.ImportMusic) {
		_, err = mediaOpenResult(nil, err)
	}
	return path, err
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--verify-encoder" {
		if err := editor.VerifyEncoder(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--verify-local" {
		if len(os.Args) != 4 && len(os.Args) != 5 {
			log.Fatal("usage: --verify-local <fixtures> <evidence> [write-failure.mp4]")
		}
		bad := ""
		if len(os.Args) == 5 {
			bad = os.Args[4]
		}
		if err := editor.VerifyLocalCandidate(os.Args[2], os.Args[3], bad); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--verify-save-loop" {
		if err := editor.VerifySaveLoop(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if os.Getenv("TANGO_RENDERER") == "" {
		// Prefer Tango's desktop GPU renderer.
		_ = os.Setenv("TANGO_RENDERER", "gpu")
	}
	recentPath := prepareDraftStorage()
	languagePath, language := prepareLanguage()
	quit := true
	app := tango.New(tango.Options{Name: appName, ID: appID, QuitOnLastClose: &quit})
	controller := editor.NewController()
	controller.EnablePlaybackTrace(os.Getenv("ONECUT_PLAYBACK_TRACE"))
	controller.SurfacePreview = runtime.GOOS == "darwin" && os.Getenv("TANGO_RENDERER") == "gpu"
	controller.EnableWindowPreview()
	defer controller.Close()
	app.OnReady(func() {
		customCaption := runtime.GOOS == "windows" || runtime.GOOS == "linux"
		var appearance tango.Appearance
		if customCaption {
			appearance.TitleBar = tango.TitleBarHidden
		}
		updateCtx, stopUpdates := context.WithCancel(context.Background())
		view := &editor.View{UpdateContext: updateCtx, Editor: controller, CustomCaption: customCaption, RecentPath: recentPath, Language: language,
			SaveLanguage:  func(choice string) error { return apptext.SavePreference(languagePath, choice) },
			OpenInstaller: func(path string) error { return shell.OpenPath(app, path) },
			RevealDraft:   func(path string) error { return shell.RevealPath(app, path) }}
		runner, surface, err := uihost.Open(app, uihost.Options{Surface: tango.SurfaceOptions{
			Title: appName, Width: 1160, Height: 760, MinWidth: 850, MinHeight: 560,
			Resizable: true, Centered: true, AcceptFiles: true, Appearance: appearance,
		}}, view.Page, ui.RunnerOptions{Theme: editor.Theme()})
		if err != nil {
			stopUpdates()
			log.Print(err)
			app.Quit()
			return
		}
		uihost.AcceptDrops(runner, surface)
		view.PickAsync = func(action editor.FileAction, filename string, done func([]string, error)) {
			go func() {
				var paths []string
				var err error
				if action == editor.ImportVideo {
					paths, err = dialog.Open(app, dialog.FileOptions{
						Parent: surface, Title: apptext.Text("导入带声音的视频"), Multiple: true,
						Filters: []dialog.FileFilter{{Name: "视频", Patterns: []string{"*.mp4", "*.mov"}}},
					})
					paths, err = mediaOpenResult(paths, err)
				} else {
					var path string
					path, err = pickFile(app, surface, filename, action)
					if path != "" {
						paths = []string{path}
					}
				}
				runner.Post(func() { done(paths, err) })
			}()
		}
		controller.SetWake(runner.Invalidate)
		stop := i18n.OnChange(func(string) { runner.Invalidate() })
		surface.OnClosed(stop)
		surface.OnClosed(stopUpdates)
		if runtime.GOOS == "linux" {
			surface.OnFocused(i18n.Refresh)
		}
		for key, action := range map[string]func(){
			"CmdOrCtrl+B":       controller.Split,
			"CmdOrCtrl+C":       view.CopyClip,
			"CmdOrCtrl+X":       view.CutClip,
			"CmdOrCtrl+V":       view.PasteClip,
			"CmdOrCtrl+Z":       controller.Undo,
			"CmdOrCtrl+Shift+Z": controller.Redo,
			"CmdOrCtrl+S":       func() { controller.SetError(controller.Save()) },
			"Backspace":         controller.Delete,
			"Delete":            controller.Delete,
			"Space":             controller.PlayPause,
			"Q":                 func() { controller.CutEdge(true) },
			"W":                 func() { controller.CutEdge(false) },
			"Left":              func() { controller.Seek(controller.Head - 1) },
			"Right":             func() { controller.Seek(controller.Head + 1) },
		} {
			if _, err := uihost.Shortcut(surface, key, func() {
				action()
				runner.Invalidate()
			}); err != nil {
				log.Printf("%s: %v", key, err)
			}
		}
	})
	if err := app.Run(); err != nil {
		log.Print(err)
	}
}

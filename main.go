//go:build cgo && (darwin || windows || (linux && !android))

package main

import (
	"context"
	"log"
	"os"
	"runtime"

	"github.com/tangoui/tango"
	"github.com/tangoui/tango/i18n"
	"github.com/tangoui/tango/sys/shell"
	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/uihost"

	"onecut/internal/core/apptext"
	"onecut/internal/core/storage"
	"onecut/internal/ui/desktop"
	"onecut/internal/ui/editor"
)

const (
	appName = editor.AppName
	appID   = "com.onecut.desktop"
)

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
	recentPath := storage.PrepareDraftStorage(appID)
	languagePath, language := storage.PrepareLanguage(appID)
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
				paths, err := desktop.PickFiles(app, surface, filename, action)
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

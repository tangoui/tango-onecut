//go:build cgo && (darwin || windows || (linux && !android))

package desktop

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/tangoui/tango"
	"github.com/tangoui/tango/sys/dialog"

	"onecut/internal/core/apptext"
	"onecut/internal/core/edit"
	"onecut/internal/ui/editor"
)

func draftFileOptions(parent *tango.Surface, action editor.FileAction, filename string) dialog.FileOptions {
	opts := dialog.FileOptions{Parent: parent}
	filter := dialog.FileFilter{Name: editor.AppName + apptext.Text(" 草稿"), Patterns: []string{"*" + edit.DraftExtension}}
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

func PickFiles(app *tango.App, surface *tango.Surface, filename string, action editor.FileAction) ([]string, error) {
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
	return paths, err
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"io"
	"os"
	"path/filepath"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

func (c *Controller) importCaptions(path string) error {
	if c.history == nil || c.Length == 0 {
		return apptext.Error("请先在时间线上放置素材")
	}
	p := c.Project()
	if p.Track(edit.CaptionTrack).Locked {
		return edit.ErrTrackLocked
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, edit.MaxSubtitleFile+1))
	if err != nil {
		return err
	}
	lines, err := edit.ParseCaptions(data, filepath.Ext(path), p.Length())
	if err != nil {
		return err
	}
	if !c.history.ReplaceCaptions(append(p.Captions, lines...)) {
		return apptext.Error("导入字幕与现有字幕重叠，或字幕未发生变化")
	}
	c.edited()
	c.aiStatus = "字幕已导入"
	return nil
}

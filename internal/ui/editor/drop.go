//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

type assetDrag struct {
	id    int
	press geom.Point
	moved bool
}

type dropMarker struct {
	active   bool
	lane, at int
	err      error
}

func (t *trackView) dropTarget(p edit.Project, pos geom.Point) (lane, at int, ok bool) {
	if !t.rect.Intersect(t.viewport).Contains(pos) || float64(pos.X) < t.origin() {
		return 0, 0, false
	}
	row := t.trackAt(pos.Y)
	order := tracksInDisplayOrder(p)
	rows := len(order)
	if row == rows && p.Lanes < edit.MaxLanes && pos.Y < t.rect.Y+rulerHeight+laneHeight*float32(rows)+newLaneHeight {
		return edit.NewTrack, t.frame(pos.X), true
	}
	if row < 0 || row >= rows {
		return 0, 0, false
	}
	return order[row], t.frame(pos.X), true
}

func (v *View) markDrop(p edit.Project, pos geom.Point, a edit.Asset) dropMarker {
	lane, at, ok := v.timelineUI.dropTarget(p, pos)
	if !ok {
		return dropMarker{}
	}
	mark := dropMarker{active: true, lane: lane, at: at}
	if a.ID == 0 {
		// Finder provides file paths only after the release.
		if p.Track(lane).Locked {
			mark.err = edit.ErrTrackLocked
		} else if lane == edit.CaptionTrack || lane == edit.LyricsTrack {
			mark.err = edit.ErrTrackIncompatible
		}
		return mark
	}
	if !v.snapOff && !(lane == 0 && p.Magnet) {
		at, _ = p.Snap(0, v.Editor.Head, at, at+a.Frames, 8/v.timelineUI.scale)
	}
	place, err := p.DropPosition(a, lane, at)
	mark.err = err
	if err == nil {
		mark.at = place.Start
	}
	return mark
}

func (v *View) assetPointer(c *ui.Context, p edit.Project) {
	for _, ev := range c.PointerEvents() {
		d := &v.assetDrag
		switch ev.Kind {
		case input.Press:
			if ev.Button == input.ButtonLeft && v.libraryRect.Contains(ev.Pos) {
				for id, hit := range v.assetTargets {
					if hit.Contains(ev.Pos) {
						*d = assetDrag{id: id, press: ev.Pos}
						break
					}
				}
			}
		case input.Move, input.Release:
			a, ok := p.Asset(d.id)
			if !ok {
				continue
			}
			d.moved = d.moved || math.Hypot(float64(ev.Pos.X-d.press.X), float64(ev.Pos.Y-d.press.Y)) >= 4
			if d.moved {
				mark := v.markDrop(p, ev.Pos, a)
				v.timelineUI.drop = mark
				if ev.Kind == input.Release && mark.active {
					if mark.err != nil {
						v.Editor.SetError(mark.err)
					} else {
						v.Editor.DropAssets([]edit.Asset{a}, mark.lane, mark.at)
					}
				}
				v.Editor.events.viewport.Notify()
			}
			if ev.Kind == input.Release {
				*d, v.timelineUI.drop = assetDrag{}, dropMarker{}
			}
		case input.Cancel:
			*d, v.timelineUI.drop = assetDrag{}, dropMarker{}
			v.Editor.events.viewport.Notify()
		}
	}
}

func probeDropped(paths []string) ([]edit.Asset, error) {
	var assets []edit.Asset
	var failures []error
	for _, path := range paths {
		a := edit.Asset{Path: path}
		var err error
		switch strings.ToLower(filepath.Ext(path)) {
		case ".mp4", ".mov":
			info, frames, probeErr := probeVideo(path)
			a.Frames, a.Silent, err = frames, !info.HasAudio, probeErr
		case ".wav", ".mp3", ".m4a", ".aac":
			a, err = probeMusic(path)
		default:
			err = checkImportFile(path)
			if err == nil {
				err = apptext.Error("不支持的文件格式")
			}
		}
		if err == nil && a.Frames <= 0 {
			err = apptext.Error("素材时长无效")
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s：%w", filepath.Base(path), err))
		} else {
			assets = append(assets, a)
		}
	}
	return assets, errors.Join(failures...)
}

func (c *Controller) DropAssets(assets []edit.Asset, track, at int) error {
	if c.history == nil || len(assets) == 0 {
		return nil
	}
	ids, err := c.history.DropAssets(assets, track, at)
	if len(ids) > 0 {
		if track != edit.LibraryOnly {
			c.Select(ids[len(ids)-1])
		}
		c.edited()
	}
	c.SetError(err)
	return err
}

func (v *View) filesDropped(drop ui.FileDrop, home bool) {
	e := v.Editor
	for _, path := range drop.Paths {
		if edit.IsDraftPath(path) {
			if len(drop.Paths) != 1 {
				e.SetError(apptext.Error("一次只能拖入一个 OneCut 草稿"))
				return
			}
			v.openRecent(path)
			return
		}
	}
	lane, at, timeline := v.timelineUI.dropTarget(e.Project(), drop.Position)
	if !home && !timeline && !v.libraryRect.Contains(drop.Position) && !v.canvasRect.Contains(drop.Position) {
		e.SetError(apptext.Error("请把文件拖到素材区、画布或时间线轨道"))
		return
	}
	assets, err := probeDropped(drop.Paths)
	if len(assets) > 0 {
		switch {
		case home:
			err = errors.Join(err, v.createDroppedDraft(assets))
		case timeline:
			if !v.snapOff && !(lane == 0 && e.Project().Magnet) {
				at, _ = e.Project().Snap(0, e.Head, at, at+assets[0].Frames, 8/v.timelineUI.scale)
			}
			err = errors.Join(err, e.DropAssets(assets, lane, at))
		default:
			err = errors.Join(err, e.DropAssets(assets, edit.LibraryOnly, 0))
			if assets[0].Audio {
				v.setLibrary(libraryAudio)
			} else {
				v.setLibrary(libraryMedia)
			}
		}
	}
	if err != nil {
		e.Status = strings.ReplaceAll(err.Error(), "\n", " · ")
	}
}

func (v *View) createDroppedDraft(assets []edit.Asset) error {
	if v.RecentPath == "" {
		return apptext.Error("无法确定 OneCut 草稿目录")
	}
	h := edit.NewHistory(edit.New("未命名"))
	ids, issue := h.DropAssets(assets, edit.AutoTrack, 0)
	if len(ids) == 0 {
		return issue
	}
	root := filepath.Join(filepath.Dir(v.RecentPath), "drafts")
	if err := os.MkdirAll(root, 0700); err != nil {
		return errors.Join(issue, err)
	}
	dir, err := os.MkdirTemp(root, "draft-")
	if err != nil {
		return errors.Join(issue, err)
	}
	path := filepath.Join(dir, tr("未命名")+edit.DraftExtension)
	if err := edit.Create(path, h.Project()); err != nil {
		_ = os.Remove(dir)
		return errors.Join(issue, err)
	}
	v.Editor.open(path, h.Project())
	v.Editor.history = h
	v.openedDraft()
	return issue
}

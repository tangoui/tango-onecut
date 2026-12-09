package edit

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"onecut/internal/core/apptext"
)

const (
	NewTrack = -2 - iota
	LibraryOnly
	AutoTrack
)

var (
	ErrTrackIncompatible = apptext.Error("素材与目标轨道类型不兼容")
	ErrDropOverlap       = apptext.Error("落点与同轨片段重叠")
)

type Placement struct{ Track, Start int }

func mediaKind(a Asset) ItemKind {
	if a.Audio {
		return MusicItem
	}
	return ""
}

func (p Project) compatibleTrack(track int, kind ItemKind) bool {
	if track == 0 {
		return kind == ""
	}
	return !slices.ContainsFunc(p.Items, func(c Item) bool { return c.Track == track && c.Kind != kind })
}

func (p Project) MoveTarget(item Item, track int) error {
	if p.Track(item.Track).Locked || p.Track(track).Locked {
		return ErrTrackLocked
	}
	if track < 0 || track >= MaxLanes || track != item.Track && !p.compatibleTrack(track, item.Kind) {
		return ErrTrackIncompatible
	}
	return nil
}

func (p Project) overlaps(track, start, end int) bool {
	return end > start && slices.ContainsFunc(p.Items, func(c Item) bool {
		return c.Track == track && c.Start < end && c.End() > start
	})
}

func (p Project) DropPosition(a Asset, track, at int) (Placement, error) {
	kind := mediaKind(a)
	switch track {
	case NewTrack:
		track = p.Lanes
	case AutoTrack:
		track = 0
		if a.Audio {
			track = p.availableLane(kind, at, a.Frames)
			if track == 0 {
				return Placement{}, apptext.Error("没有可用的音频轨道")
			}
		}
	}
	if track >= MaxLanes {
		return Placement{}, apptext.Error("轨道数量已达上限")
	}
	if p.Track(track).Locked {
		return Placement{}, ErrTrackLocked
	}
	if track < 0 || !p.compatibleTrack(track, kind) {
		return Placement{}, ErrTrackIncompatible
	}
	at = max(0, min(at, MaxFrames))
	if track == 0 && p.Magnet {
		boundary := 0
		for _, c := range p.Items {
			if c.Track != 0 || at < c.Start+(c.Duration+1)/2 {
				break
			}
			boundary = c.End()
		}
		for _, child := range p.Items {
			if child.Anchor != 0 && p.Track(child.Track).Locked {
				parent, _ := p.Item(child.Anchor)
				if parent.Start >= boundary {
					return Placement{}, ErrTrackLocked
				}
			}
		}
		if a.Frames > MaxFrames-p.MainLength() {
			return Placement{}, apptext.Error("片段超出时间线上限")
		}
		at = boundary
	} else if p.overlaps(track, at, at+min(a.Frames, MaxFrames)) {
		return Placement{}, ErrDropOverlap
	}
	if a.Frames <= 0 || a.Frames > MaxFrames-at {
		return Placement{}, apptext.Error("片段超出时间线上限")
	}
	return Placement{Track: track, Start: at}, nil
}

// DropAssets imports and places the accepted files in order, committing once.
// A rejected file leaves its staging copy untouched and is reported by name.
func (h *History) DropAssets(assets []Asset, track, at int) ([]int, error) {
	staging := History{current: h.current}
	var ids []int
	var failures []error
	newLanes := make(map[ItemKind]int)
	for _, asset := range assets {
		lane := track
		kind := mediaKind(asset)
		if existing, ok := newLanes[kind]; track == NewTrack && ok {
			lane = existing
		}
		id, place, err := staging.stageDrop(asset, lane, at)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s：%w", filepath.Base(asset.Path), err))
			continue
		}
		if id == 0 {
			continue
		}
		ids = append(ids, id)
		if track != LibraryOnly {
			at = place.Start + asset.Frames
			newLanes[kind] = place.Track
		}
	}
	if len(ids) > 0 {
		h.commit(staging.current)
	}
	return ids, errors.Join(failures...)
}

func (h *History) stageDrop(asset Asset, track, at int) (int, Placement, error) {
	p := h.Project()
	if asset.Path == "" || asset.Frames <= 0 || asset.Frames > MaxFrames {
		return 0, Placement{}, apptext.Error("素材时长无效或超出上限")
	}
	path, err := filepath.Abs(asset.Path)
	if err != nil {
		return 0, Placement{}, err
	}
	asset.ID, asset.Path = 0, path
	for _, known := range p.Assets {
		if known.Path == asset.Path {
			asset = known
			break
		}
	}
	if asset.ID == 0 {
		if len(p.Assets) >= MaxAssets {
			return 0, Placement{}, apptext.Error("素材数量已达上限")
		}
		asset.ID = p.id()
		p.Assets = append(p.Assets, asset)
	} else if track == LibraryOnly {
		return 0, Placement{}, apptext.Error("素材已在草稿中")
	}
	if track == LibraryOnly {
		h.current = p
		return asset.ID, Placement{}, nil
	}
	place, err := p.DropPosition(asset, track, at)
	if err != nil {
		return 0, Placement{}, err
	}
	item := Item{ID: p.id(), Asset: asset.ID, Kind: mediaKind(asset), Track: place.Track, Start: place.Start, Duration: asset.Frames}
	if item.Track > 0 && !asset.Audio {
		item.Style = item.Appearance()
		item.Style.Scale = 40
	}
	p.Lanes = max(p.Lanes, item.Track+1)
	if item.Track == 0 && p.Magnet {
		index := slices.IndexFunc(p.Items, func(c Item) bool { return c.Track != 0 || c.Start >= item.Start })
		if index < 0 {
			index = len(p.Items)
		}
		p.Items = slices.Insert(p.Items, index, item)
	} else {
		p.Items = append(p.Items, item)
	}
	if err := h.normalize(&p); err != nil {
		return 0, Placement{}, err
	}
	h.current = p
	return item.ID, place, nil
}

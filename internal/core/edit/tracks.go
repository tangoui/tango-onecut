package edit

import (
	"slices"

	"onecut/internal/core/apptext"
)

// CaptionTrack is a draft key. The subtitle row is drawn after the media lanes.
const CaptionTrack = -1
const LyricsTrack = -5

func (p Project) validTrack(track int) bool {
	return track == LyricsTrack || track == CaptionTrack || track >= 0 && track < p.Lanes
}

type TrackState struct {
	Locked bool `json:"locked,omitempty"`
	Hidden bool `json:"hidden,omitempty"`
	Muted  bool `json:"muted,omitempty"`
}

var ErrTrackLocked = apptext.Error("轨道已锁定，请先解锁")

func (p Project) Track(track int) TrackState { return p.Tracks[track] }

func (p Project) HasLockedTracks() bool {
	for _, state := range p.Tracks {
		if state.Locked {
			return true
		}
	}
	return false
}

func (p Project) TrackEffects(track int) (hide, mute bool) {
	switch track {
	case 0:
		if p.MainLength() == 0 {
			return true, true
		}
	case CaptionTrack, LyricsTrack:
		return true, false
	}
	for _, item := range p.Items {
		if item.Track == track {
			hide = hide || item.Kind != MusicItem
			mute = mute || p.itemHasAudio(item)
		}
	}
	return hide, mute
}

func (h *History) SetTrack(track int, state TrackState) bool {
	p := h.Project()
	if !p.validTrack(track) || p.Track(track) == state || track < 0 && state.Muted {
		return false
	}
	if state == (TrackState{}) {
		delete(p.Tracks, track)
	} else {
		if p.Tracks == nil {
			p.Tracks = make(map[int]TrackState)
		}
		p.Tracks[track] = state
	}
	h.commit(p)
	return true
}

// Locked tracks keep their contents, timing, source, bindings and transitions.
func (p Project) preservesLocked(next Project) bool {
	if !p.HasLockedTracks() {
		return true
	}
	if p.Track(CaptionTrack).Locked && !slices.Equal(p.Captions, next.Captions) ||
		p.Track(LyricsTrack).Locked && !slices.Equal(p.Lyrics, next.Lyrics) ||
		p.Track(0).Locked && !slices.Equal(p.Transitions, next.Transitions) {
		return false
	}
	locked := make(map[int]Item)
	for _, item := range p.Items {
		if p.Track(item.Track).Locked {
			locked[item.ID] = item
		}
	}
	checked := make(map[int]bool)
	for _, item := range next.Items {
		if !p.Track(item.Track).Locked {
			continue
		}
		if locked[item.ID] != item {
			return false
		}
		delete(locked, item.ID)
		if item.Asset != 0 && !checked[item.Asset] {
			old, _ := p.Asset(item.Asset)
			asset, _ := next.Asset(item.Asset)
			if old != asset {
				return false
			}
			checked[item.Asset] = true
		}
	}
	return len(locked) == 0
}

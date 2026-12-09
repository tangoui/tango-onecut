package edit

import (
	"slices"

	"onecut/internal/core/apptext"
)

func (c Item) AudioGain(at float64, suppressFadeOut bool) float64 {
	s := c.Appearance()
	gain := c.ValueAt(KeyGain, at) / 100
	if s.FadeIn > 0 {
		gain *= max(0, min(1, at/float64(s.FadeIn)))
	}
	if s.FadeOut > 0 && !suppressFadeOut {
		gain *= max(0, min(1, (float64(c.Duration)-at)/float64(s.FadeOut)))
	}
	return gain
}

func (p Project) validateBeats() error {
	last, end := -1, p.Length()
	for _, at := range p.Beats {
		if at <= last || at >= end {
			return apptext.Error("踩点超出时间线或顺序无效")
		}
		last = at
	}
	return nil
}

func (h *History) ToggleBeat(at int) bool {
	p := h.Project()
	if at < 0 || at >= p.Length() {
		return false
	}
	i, found := slices.BinarySearch(p.Beats, at)
	if found {
		p.Beats = slices.Delete(p.Beats, i, i+1)
	} else {
		p.Beats = slices.Insert(p.Beats, i, at)
	}
	h.commit(p)
	return true
}

func (h *History) AddBeats(beats []int) bool {
	p := h.Project()
	p.Beats = append(p.Beats, beats...)
	slices.Sort(p.Beats)
	p.Beats = slices.Compact(p.Beats)
	if slices.Equal(p.Beats, h.current.Beats) || p.validateBeats() != nil {
		return false
	}
	h.commit(p)
	return true
}

func (h *History) SetDenoise(id, strength int) bool {
	if strength < 0 || strength > 100 {
		return false
	}
	p := h.Project()
	for i, item := range p.Items {
		if item.ID == id && (item.Kind == "" || item.Kind == MusicItem) && !p.Track(item.Track).Locked {
			p.Items[i].Denoise = strength
			return h.finish(p)
		}
	}
	return false
}

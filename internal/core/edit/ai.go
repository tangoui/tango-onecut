package edit

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"onecut/internal/core/apptext"
)

type Interval struct{ Start, End int }
type Caption struct {
	Start, End int
	Text       string
	Style      CaptionStyle `json:"style,omitzero"`
}
type Matte struct {
	Key               string
	Strength, Feather int
}

func (m Matte) Valid() bool {
	if m.Key == "" {
		return m.Strength == 0 && m.Feather == 0
	}
	if len(m.Key) != 64 || m.Strength < 0 || m.Strength > 100 || m.Feather < 0 || m.Feather > 100 {
		return false
	}
	for _, r := range m.Key {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (p Project) validateCaptions() error {
	if !p.CaptionStyle.valid() {
		return apptext.Error("字幕轨样式无效")
	}
	if p.Fillers != nil && !validFillers(*p.Fillers) {
		return apptext.Error("口误词表无效")
	}
	length := p.Length()
	for _, lines := range [][]Caption{p.Captions, p.Lyrics} {
		end := 0
		for _, c := range lines {
			if c.Start < end || c.End <= c.Start || c.End > length || strings.TrimSpace(c.Text) == "" || !utf8.ValidString(c.Text) || len(c.Text) > 8192 || !c.Style.valid() {
				return apptext.Error("字幕时间或文字无效")
			}
			end = c.End
		}
	}
	return nil
}

func (p *Project) trimCaptions() {
	end := p.Length()
	for _, lines := range []*[]Caption{&p.Captions, &p.Lyrics} {
		for i := range *lines {
			(*lines)[i].End = min(end, (*lines)[i].End)
		}
		*lines = slices.DeleteFunc(*lines, func(c Caption) bool { return c.Start >= c.End })
	}
}

func (p Project) CaptionAt(frame int) (Caption, bool) {
	return p.textAt(frame, CaptionTrack, p.Captions)
}

func (p Project) LyricAt(frame int) (Caption, bool) {
	return p.textAt(frame, LyricsTrack, p.Lyrics)
}

func (p Project) textAt(frame, track int, cues []Caption) (Caption, bool) {
	if p.Track(track).Hidden {
		return Caption{}, false
	}
	i := sort.Search(len(cues), func(i int) bool { return cues[i].End > frame })
	if i < len(cues) && frame >= cues[i].Start {
		return cues[i], true
	}
	return Caption{}, false
}

func validFillers(words string) bool {
	return len(words) <= 4096 && utf8.ValidString(words) && !strings.ContainsRune(words, 0)
}

func (h *History) SetFillers(words string) bool {
	if !validFillers(words) || h.current.Fillers != nil && *h.current.Fillers == words {
		return false
	}
	p := h.Project()
	p.Fillers = &words
	h.commit(p)
	return true
}

func (h *History) ReplaceLyrics(captions []Caption) bool {
	if h.current.Track(LyricsTrack).Locked {
		return false
	}
	p := h.Project()
	p.Lyrics = slices.Clone(captions)
	slices.SortStableFunc(p.Lyrics, func(a, b Caption) int { return a.Start - b.Start })
	if p.validateCaptions() != nil || slices.Equal(h.current.Lyrics, p.Lyrics) {
		return false
	}
	h.commit(p)
	return true
}

func (h *History) ReplaceCaptions(captions []Caption) bool {
	if h.current.Track(CaptionTrack).Locked {
		return false
	}
	p := h.Project()
	p.Captions = slices.Clone(captions)
	slices.SortStableFunc(p.Captions, func(a, b Caption) int { return a.Start - b.Start })
	if p.validateCaptions() != nil || slices.Equal(h.current.Captions, p.Captions) {
		return false
	}
	h.commit(p)
	return true
}

func (h *History) SetMatte(id int, m Matte) bool {
	if !m.Valid() {
		return false
	}
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Kind == "" && c.Matte != m && !p.Track(c.Track).Locked {
			p.Items[i].Matte = m
			if m.Key != "" {
				p.Items[i].Chroma.Enabled = false
			}
			h.commit(p)
			return true
		}
	}
	return false
}

// RemoveRanges applies a common time map to all lanes. The already-mapped
// result is committed directly so bound side tracks are not displaced twice.
func (h *History) RemoveRanges(ranges []Interval) bool {
	p := h.Project()
	ranges = slices.Clone(ranges)
	slices.SortFunc(ranges, func(a, b Interval) int { return a.Start - b.Start })
	last := 0
	for _, r := range ranges {
		if r.Start < last || r.End <= r.Start || r.End > p.Length() {
			return false
		}
		for _, t := range p.Transitions {
			right, _ := p.Item(t.Right)
			if r.Start < right.Start+t.Frames && r.End > right.Start {
				return false
			}
		}
		last = r.End
	}
	if len(ranges) == 0 {
		return false
	}
	mapTime := func(n int) int {
		at := n
		for _, r := range ranges {
			if r.Start >= n {
				break
			}
			at -= min(r.End, n) - r.Start
		}
		return at
	}
	type fragment struct {
		orig Interval
		item Item
	}
	byID := make(map[int][]fragment)
	var items []Item
	for _, c := range p.Items {
		add := func(a, b int) {
			if a >= b {
				return
			}
			part := c
			part.mapKeyframes(float64(c.Start-a), 1)
			if c.canRetime() {
				part = part.playbackWindow(a-c.Start, b-c.Start)
			}
			if len(byID[c.ID]) > 0 {
				part.ID = p.id()
			}
			part.Start, part.Duration = mapTime(a), b-a
			byID[c.ID] = append(byID[c.ID], fragment{Interval{a, b}, part})
		}
		start := c.Start
		for _, r := range ranges {
			if r.End <= start {
				continue
			}
			if r.Start >= c.End() {
				break
			}
			add(start, min(r.Start, c.End()))
			start = max(start, r.End)
		}
		add(start, c.End())
	}
	for _, c := range p.Items {
		for _, f := range byID[c.ID] {
			part := f.item
			if c.Anchor != 0 {
				part.Anchor = 0
				for _, parent := range byID[c.Anchor] {
					if part.Anchor == 0 || parent.orig.Start <= f.orig.Start {
						part.Anchor = parent.item.ID
					}
				}
			}
			items = append(items, part)
		}
	}
	for i, t := range p.Transitions {
		if left := byID[t.Left]; len(left) > 0 {
			p.Transitions[i].Left = left[len(left)-1].item.ID
		}
		if right := byID[t.Right]; len(right) > 0 {
			p.Transitions[i].Right = right[0].item.ID
		}
	}
	for _, lines := range [][]Caption{p.Captions, p.Lyrics} {
		for i, c := range lines {
			lines[i].Start, lines[i].End = mapTime(c.Start), mapTime(c.End)
		}
	}
	p.Items = items
	p.sort()
	p.pruneTransitions()
	p.trimCaptions()
	if p.Cover.Kind == CoverFrame {
		p.Cover.Frame = mapTime(p.Cover.Frame)
		p.trimCover()
	}
	for i, at := range p.Beats {
		p.Beats[i] = mapTime(at)
	}
	length := p.Length()
	p.Beats = slices.DeleteFunc(slices.Compact(p.Beats), func(at int) bool { return at >= length })
	if !h.current.preservesLocked(p) || p.validate() != nil {
		return false
	}
	h.commit(p)
	return true
}

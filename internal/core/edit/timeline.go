package edit

import (
	"path/filepath"
	"slices"
	"sort"

	"onecut/internal/core/apptext"
)

const MaxLanes = 8
const MaxAssets = 32
const MaxFrames = FPS * 60 * 60 * 12
const MaxItems = 10000

type Asset struct {
	ID      int    `json:"id"`
	Path    string `json:"path"`
	Frames  int    `json:"frames"`
	Audio   bool   `json:"audio,omitempty"`
	Silent  bool   `json:"silent,omitempty"`
	Sticker bool   `json:"sticker,omitempty"`
}

type Item struct {
	ID         int              `json:"id"`
	Asset      int              `json:"asset"`
	Track      int              `json:"track"`
	Start      int              `json:"start"`
	In         int              `json:"in"`
	Duration   int              `json:"duration"`
	Frozen     bool             `json:"frozen,omitempty"`
	Anchor     int              `json:"anchor,omitempty"`
	Kind       ItemKind         `json:"kind,omitempty"`
	Text       string           `json:"text,omitempty"`
	Style      Style            `json:"style,omitzero"`
	Type       TextStyle        `json:"typography,omitzero"`
	Matte      Matte            `json:"matte,omitzero"`
	Look       Look             `json:"look,omitzero"`
	Rate       int              `json:"rate,omitempty"`
	Phase      int              `json:"phase,omitempty"`
	Span       int              `json:"span,omitempty"`
	Keys       *Keyframes       `json:"keyframes,omitempty"`
	Reversed   bool             `json:"reversed,omitempty"`
	Curve      *SpeedCurve      `json:"speedCurve,omitempty"`
	CurveFrom  float64          `json:"curveFrom,omitempty"`
	CurveTo    float64          `json:"curveTo,omitempty"`
	Mask       Mask             `json:"mask,omitzero"`
	Chroma     Chroma           `json:"chroma,omitzero"`
	Denoise    int              `json:"denoise,omitempty"`
	Grade      Grade            `json:"grade,omitzero"`
	Background CanvasBackground `json:"background,omitzero"`
}

func (c Item) End() int    { return c.Start + c.Duration }
func (p *Project) id() int { id := p.NextID; p.NextID++; return id }

func (p Project) MainLength() int {
	var end int
	for _, c := range p.Items {
		if c.Track == 0 {
			end = max(end, c.End())
		}
	}
	return end
}

func (p Project) HasSecondary() bool {
	return slices.ContainsFunc(p.Items, func(c Item) bool { return c.Track > 0 })
}

func (p Project) Item(id int) (Item, bool) {
	for _, c := range p.Items {
		if c.ID == id {
			return c, true
		}
	}
	return Item{}, false
}

func (p Project) Asset(id int) (Asset, bool) {
	for _, a := range p.Assets {
		if a.ID == id {
			return a, true
		}
	}
	return Asset{}, false
}

func (p Project) Hit(track, frame int) (Item, bool) {
	i := sort.Search(len(p.Items), func(i int) bool {
		c := p.Items[i]
		return c.Track > track || (c.Track == track && c.End() > frame)
	})
	if i < len(p.Items) && p.Items[i].Track == track && p.Items[i].Start <= frame {
		return p.Items[i], true
	}
	return Item{}, false
}

func (p Project) Sample(frame int) (Item, int, bool) {
	c, ok := p.Hit(0, frame)
	if !ok {
		return c, 0, false
	}
	return c, c.SourceAt(frame - c.Start), true
}

func migrate(name, path string, frames int, clips []Clip) Project {
	p := New(name)
	if path == "" && len(clips) == 0 && frames == 0 {
		return p
	}
	a := Asset{ID: p.id(), Path: path, Frames: frames}
	p.Assets = []Asset{a}
	at := 0
	for _, c := range clips {
		p.Items = append(p.Items, Item{ID: p.id(), Asset: a.ID, Start: at, In: c.In, Duration: c.Out - c.In})
		at += c.Out - c.In
	}
	p.refreshLegacy()
	return p
}

func (p *Project) refreshLegacy() {
	p.Source, p.SourceFrames, p.Clips = "", 0, nil
	if len(p.Assets) > 0 {
		p.Source, p.SourceFrames = p.Assets[0].Path, p.Assets[0].Frames
	}
	for _, c := range p.Items {
		if c.Track == 0 {
			p.Clips = append(p.Clips, Clip{c.In, (c.SourceStart() + c.SourceSpan() + 99) / 100})
		}
	}
}

func (p *Project) sort() {
	slices.SortStableFunc(p.Items, func(a, b Item) int {
		if a.Track != b.Track {
			return a.Track - b.Track
		}
		return a.Start - b.Start
	})
}

func (p Project) validate() error {
	if p.Version != Version || p.Name == "" || p.NextID < 1 || p.Lanes < 1 || p.Lanes > MaxLanes ||
		len(p.Assets) > MaxAssets || len(p.Items) > MaxItems {
		return apptext.Error("草稿版本或容量无效")
	}
	for track, state := range p.Tracks {
		if !p.validTrack(track) || track < 0 && state.Muted {
			return apptext.Error("草稿含有无效轨道状态")
		}
	}
	ids := make(map[int]bool)
	assets := make(map[int]Asset)
	main := make(map[int]bool)
	var laneKinds [MaxLanes]ItemKind
	var laneUsed [MaxLanes]bool
	for _, a := range p.Assets {
		if a.ID <= 0 || a.ID >= p.NextID || ids[a.ID] || a.Path == "" || a.Frames <= 0 || a.Frames > MaxFrames ||
			a.Sticker && (a.Audio || !a.Silent || a.Frames != 1) {
			return apptext.Error("草稿含有无效素材")
		}
		ids[a.ID], assets[a.ID] = true, a
	}
	prevTrack, prevEnd := 0, 0
	for _, c := range p.Items {
		if c.Track < prevTrack || c.Track >= p.Lanes || c.ID <= 0 || c.ID >= p.NextID || ids[c.ID] ||
			c.Start < 0 || c.Start > MaxFrames || c.Duration <= 0 || c.Duration > MaxFrames-c.Start || !c.valid(assets[c.Asset]) {
			return apptext.Error("草稿含有无效片段")
		}
		if c.Track != prevTrack {
			prevEnd = 0
		}
		if laneUsed[c.Track] && (laneKinds[c.Track] == EffectItem) != (c.Kind == EffectItem) {
			return apptext.Error("特效轨包含其他片段")
		}
		laneKinds[c.Track], laneUsed[c.Track] = c.Kind, true
		if c.Start < prevEnd || (c.Track == 0 && (c.Anchor != 0 || (p.Magnet && c.Start != prevEnd))) ||
			(c.Anchor != 0 && !main[c.Anchor]) {
			return apptext.Error("片段重叠或绑定已失效")
		}
		if c.Track == 0 {
			main[c.ID] = true
		}
		ids[c.ID] = true
		prevTrack, prevEnd = c.Track, c.End()
	}
	if err := p.validateScene(); err != nil {
		return err
	}
	if err := p.validateBeats(); err != nil {
		return err
	}
	if !p.Cover.valid(p.Length()) {
		return apptext.Error("草稿封面无效")
	}
	return p.validateCaptions()
}

// Apply the main clip's displacement to each anchored child once per edit.
func (h *History) normalize(p *Project) error {
	p.sort()
	if p.Magnet {
		pos := 0
		for i, c := range p.Items {
			if c.Track != 0 {
				break
			}
			p.Items[i].Start = pos
			pos += c.Duration
		}
	}
	before, after := make(map[int]Item), make(map[int]Item)
	for _, c := range h.current.Items {
		if c.Track == 0 {
			before[c.ID] = c
		}
	}
	for _, c := range p.Items {
		if c.Track == 0 {
			after[c.ID] = c
		}
	}
	for i, c := range p.Items {
		if c.Anchor == 0 {
			continue
		}
		old, wasMain := before[c.Anchor]
		parent, isMain := after[c.Anchor]
		if !isMain {
			p.Items[i].Anchor = 0
		} else if wasMain {
			p.Items[i].Start += parent.Start - old.Start
		}
	}
	p.sort()
	p.pruneTransitions()
	p.trimCaptions()
	p.trimCover()
	if len(p.Beats) > 0 {
		length := p.Length()
		p.Beats = slices.DeleteFunc(p.Beats, func(at int) bool { return at >= length })
	}
	if !h.current.preservesLocked(*p) {
		return ErrTrackLocked
	}
	return p.validate()
}

func (h *History) finish(p Project) bool {
	if h.normalize(&p) != nil || (p.Magnet == h.current.Magnet && p.Lanes == h.current.Lanes &&
		p.Ratio == h.current.Ratio && p.Cover == h.current.Cover && slices.Equal(p.Transitions, h.current.Transitions) &&
		slices.Equal(p.Captions, h.current.Captions) &&
		slices.Equal(p.Lyrics, h.current.Lyrics) &&
		slices.Equal(p.Items, h.current.Items) && slices.Equal(p.Assets, h.current.Assets)) {
		return false
	}
	h.commit(p)
	return true
}

func (h *History) SetMagnet(on bool) bool {
	p := h.Project()
	p.Magnet = on
	return h.finish(p)
}

func (h *History) AddLane() bool {
	p := h.Project()
	if p.Lanes >= MaxLanes {
		return false
	}
	p.Lanes++
	return h.finish(p)
}

func (h *History) Add(asset, start, track, duration int) (int, bool) {
	p := h.Project()
	a, ok := p.Asset(asset)
	if !ok || a.Audio || a.Sticker || start < 0 || track < 0 || track >= MaxLanes || !p.compatibleTrack(track, "") {
		return 0, false
	}
	p.Lanes = max(p.Lanes, track+1)
	if duration == 0 {
		duration = a.Frames
	}
	id := p.id()
	c := Item{ID: id, Asset: asset, Start: start, Track: track, Duration: duration}
	p.Items = append(p.Items, c)
	return id, h.finish(p)
}

func (h *History) Move(id, track, start int) bool {
	if track < 0 || track >= MaxLanes || start < 0 {
		return false
	}
	p := h.Project()
	for i, c := range p.Items {
		if c.ID != id {
			continue
		}
		if p.MoveTarget(c, track) != nil {
			return false
		}
		if c.Track != track {
			c.Anchor = 0
		}
		c.Track, c.Start = track, start
		p.Lanes = max(p.Lanes, track+1)
		p.Items[i] = c
		if track == 0 && p.Magnet {
			p.Items = slices.Delete(p.Items, i, i+1)
			pos := 0
			for pos < len(p.Items) && p.Items[pos].Track == 0 && start >= p.Items[pos].Start+p.Items[pos].Duration/2 {
				pos++
			}
			p.Items = slices.Insert(p.Items, pos, c)
			// Preserve the insertion order when finish sorts the edit.
			for j, next := range p.Items {
				if next.Track == 0 {
					p.Items[j].Start = j
				}
			}
		}
		return h.finish(p)
	}
	return false
}

func (h *History) Trim(id int, left bool, edge int) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID != id {
			continue
		}
		a, _ := p.Asset(c.Asset)
		if c.Reversed || c.Curve != nil {
			low := 0
			if c.Track == 0 && p.Magnet {
				low = c.Start - (MaxFrames - c.Duration)
			}
			c, delta := c.trimPlayback(left, max(low, edge), a.Frames)
			if left {
				c.mapKeyframes(-float64(delta), 1)
				if c.Track != 0 || !p.Magnet {
					c.Start += delta
				}
			}
			p.Items[i] = c
			return h.finish(p)
		}
		if left {
			low := 0
			if !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) {
				low = max(0, c.Start-c.SourceStart()/c.Speed())
			}
			edge = max(low, min(edge, c.End()-1))
			delta := edge - c.Start
			span := c.SourceSpan()
			c.Start, c.Duration = edge, c.Duration-delta
			c.mapKeyframes(-float64(delta), 1)
			if !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) {
				c.setSource(c.SourceStart()+delta*c.Speed(), span-delta*c.Speed())
			}
			if c.Track == 0 && p.Magnet {
				c.Start = p.Items[i].Start
			}
		} else {
			limit := MaxFrames - c.Start
			if !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) {
				limit = (a.Frames*100 - c.SourceStart() + c.Speed() - 1) / c.Speed()
			}
			previous := c.Duration
			c.Duration = max(1, min(edge-c.Start, limit))
			if !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) {
				if c.Duration != previous {
					c.setSource(c.SourceStart(), min(c.Duration*c.Speed(), a.Frames*100-c.SourceStart()))
				}
			}
		}
		p.Items[i] = c
		return h.finish(p)
	}
	return false
}

func (h *History) CutEdge(id int, left bool, at int) bool {
	c, ok := h.current.Item(id)
	return ok && at > c.Start && at < c.End() && h.Trim(id, left, at)
}

func split(p *Project, i, at int) Item {
	c := p.Items[i]
	right := c
	right.ID, right.Start = p.id(), at
	right.Duration = c.End() - at
	right.mapKeyframes(float64(c.Start-at), 1)
	p.Items[i].Duration = at - c.Start
	if c.Reversed || c.Curve != nil {
		p.Items[i] = c.playbackWindow(0, at-c.Start)
		mapped := c.playbackWindow(at-c.Start, c.Duration)
		right.CurveFrom, right.CurveTo = mapped.CurveFrom, mapped.CurveTo
		right.setSource(mapped.SourceStart(), mapped.SourceSpan())
	} else if !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) {
		used := (at - c.Start) * c.Speed()
		p.Items[i].setSource(c.SourceStart(), used)
		right.setSource(c.SourceStart()+used, c.SourceSpan()-used)
	}
	for j, child := range p.Items {
		if child.Anchor == c.ID && child.Start >= at {
			p.Items[j].Anchor = right.ID
		}
	}
	return right
}

func (h *History) SplitItem(id, at int) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Start < at && at < c.End() {
			right := split(&p, i, at)
			p.Items = append(p.Items, right)
			return h.finish(p)
		}
	}
	return false
}

func (h *History) Freeze(id, at, duration int) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID != id || c.Frozen || c.Kind != "" || at < c.Start || at >= c.End() || duration <= 0 {
			continue
		}
		if at > c.Start {
			right := split(&p, i, at)
			p.Items = append(p.Items, right)
		}
		shifted := make(map[int]bool)
		for j, next := range p.Items {
			if next.Track == c.Track && next.Start >= at {
				p.Items[j].Start += duration
				shifted[next.ID] = true
			}
		}
		// Newly split main items have no old position in finish.
		for j, child := range p.Items {
			if _, existed := h.current.Item(child.Anchor); child.Anchor != 0 && !existed && shifted[child.Anchor] {
				p.Items[j].Start += duration
			}
		}
		p.Items = append(p.Items, Item{ID: p.id(), Asset: c.Asset, Track: c.Track, Start: at, In: c.SourceAt(at - c.Start),
			Duration: duration, Frozen: true, Anchor: c.Anchor})
		return h.finish(p)
	}
	return false
}

func (h *History) Remove(id int) bool {
	if id == 0 {
		return false
	}
	p := h.Project()
	p.Items = slices.DeleteFunc(p.Items, func(c Item) bool { return c.ID == id || c.Anchor == id })
	return h.finish(p)
}

func (h *History) Bind(id, parent int) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Track > 0 {
			p.Items[i].Anchor = parent
			return h.finish(p)
		}
	}
	return false
}

func (h *History) Relink(id int, path string, frames int) bool {
	asset, ok := h.current.Asset(id)
	if !ok {
		return false
	}
	asset.Path, asset.Frames = path, frames
	return h.RelinkAsset(id, asset)
}

func (h *History) RelinkAsset(id int, replacement Asset) bool {
	p := h.Project()
	abs, err := filepath.Abs(replacement.Path)
	if err != nil || replacement.Path == "" {
		return false
	}
	for i, a := range p.Assets {
		if a.ID == id && a.Audio == replacement.Audio && a.Sticker == replacement.Sticker {
			replacement.ID, replacement.Path = id, abs
			p.Assets[i] = replacement
			return h.finish(p)
		}
	}
	return false
}

func (p Project) Snap(exclude, head, start, end int, tolerance float64) (int, bool) {
	best, dist := start, tolerance+0.00001
	check := func(point, edge int) {
		d := point - edge
		if delta := float64(max(-d, d)); delta < dist {
			best, dist = start+d, delta
		}
	}
	for _, point := range []int{0, head} {
		check(point, start)
		if end > start {
			check(point, end)
		}
	}
	for j, edge := range []int{start, end} {
		if j == 1 && end <= start {
			break
		}
		i, _ := slices.BinarySearch(p.Beats, edge)
		if i < len(p.Beats) {
			check(p.Beats[i], edge)
		}
		if i > 0 {
			check(p.Beats[i-1], edge)
		}
	}
	for _, c := range p.Items {
		if c.ID == exclude {
			continue
		}
		for _, point := range []int{c.Start, c.End()} {
			check(point, start)
			if end > start {
				check(point, end)
			}
		}
	}
	return max(0, best), dist <= tolerance
}

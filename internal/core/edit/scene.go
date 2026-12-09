package edit

import (
	"math"
	"slices"
	"unicode/utf8"

	"onecut/internal/core/apptext"
)

type Ratio string

const (
	Wide    Ratio = "16:9"
	Tall    Ratio = "9:16"
	Square  Ratio = "1:1"
	Classic Ratio = "4:3"
)

func (r Ratio) Dimensions(short int) (int, int) {
	switch r {
	case Tall:
		return short, short * 16 / 9
	case Square:
		return short, short
	case Classic:
		return short * 4 / 3, short
	default:
		return short * 16 / 9, short
	}
}

type ItemKind string

const (
	TextItem    ItemKind = "text"
	StickerItem ItemKind = "sticker"
	MusicItem   ItemKind = "music"
)

type Style struct {
	X, Y, Scale                int
	Opacity, Light, Saturation int
	Gain                       int
	FadeIn, FadeOut            int
	Mute                       bool
	Filter                     string
	Color                      uint32
	Radius                     int
}

func (c Item) Appearance() Style {
	if c.Style.Scale == 0 {
		return Style{Scale: 100, Opacity: 100, Saturation: 100, Gain: 100}
	}
	return c.Style
}

func (c Item) valid(a Asset) bool {
	if !c.Background.valid() || c.Kind != "" && (c.Background != (CanvasBackground{}) || c.Style.Radius != 0) {
		return false
	}
	if !c.Grade.valid() || c.Kind != "" && c.Grade != (Grade{}) {
		return false
	}
	if c.Denoise < 0 || c.Denoise > 100 || c.Denoise > 0 && c.Kind != "" && c.Kind != MusicItem {
		return false
	}
	if !c.Matte.Valid() || (c.Kind != "" && c.Matte.Key != "") || !c.Look.valid() || !c.rateValid() || !c.keyframesValid() {
		return false
	}
	if !c.Mask.valid() || !c.Chroma.valid() || c.Chroma.Enabled && c.Matte.Key != "" ||
		c.Kind != "" && (c.Mask != (Mask{}) || c.Chroma != (Chroma{})) {
		return false
	}
	if c.Kind == TextItem {
		if !c.Type.Valid() {
			return false
		}
	} else if c.Type != (TextStyle{}) || c.Look.In.glyph() || c.Look.Out.glyph() || c.Look.Loop.glyph() {
		return false
	}
	s := c.Appearance()
	if c.Style.Scale == 0 && c.Style != (Style{}) {
		return false
	}
	if s.Scale < 10 || s.Scale > 400 || s.X < -200 || s.X > 200 || s.Y < -200 || s.Y > 200 ||
		s.Opacity < 0 || s.Opacity > 100 || s.Radius < 0 || s.Radius > 100 || s.Light < -100 || s.Light > 100 || s.Saturation < 0 || s.Saturation > 200 ||
		s.Gain < 0 || s.Gain > 200 || s.FadeIn < 0 || s.FadeOut < 0 || s.FadeIn > 300 || s.FadeOut > 300 ||
		(s.Filter != "" && s.Filter != "mono" && s.Filter != "warm") || s.Color > 0xffffff {
		return false
	}
	switch c.Kind {
	case EffectItem:
		return c.Asset == 0 && c.Track > 0 && !c.Frozen && c.In == 0 && PresetIndex(Effects, c.Text) >= 0 &&
			c.Look == (Look{Strength: c.Look.Strength})
	case TextItem:
		return c.Asset == 0 && c.Track > 0 && !c.Frozen && c.In == 0 && len(c.Text) <= 512 && utf8.ValidString(c.Text)
	case StickerItem:
		return c.Track > 0 && !c.Frozen && c.In == 0 &&
			(c.Asset == 0 && PresetIndex(Stickers, c.Text) >= 0 || a.Sticker && c.Text == "")
	case MusicItem:
		if !a.Audio || c.Track == 0 || c.Frozen {
			return false
		}
	case "":
		if a.Audio {
			return false
		}
	default:
		return false
	}
	return a.ID != 0 && !a.Sticker && c.In >= 0 && c.In < a.Frames && (c.Frozen || c.SourceSpan() <= a.Frames*100-c.SourceStart())
}

type Transition struct {
	Left, Right int
	Frames      int
	Kind        string `json:"kind,omitempty"`
}

type Layer struct {
	Item           Item
	Source         int
	SourcePosition float64
	Mix            float64
	track          TrackState
	audio          bool
}

func (l Layer) Visible() bool { return l.Item.Kind != MusicItem && !l.track.Hidden }

func (l Layer) Audible() bool { return l.audio }

func (p Project) ItemAudible(c Item) bool {
	s := c.Appearance()
	return p.itemHasAudio(c) && !p.Track(c.Track).Muted && !s.Mute && (s.Gain != 0 || len(c.keyTrack(KeyGain)) > 0)
}

func (p Project) itemHasAudio(c Item) bool {
	a, ok := p.Asset(c.Asset)
	return ok && !a.Sticker && !c.Frozen && !a.Silent
}

func (p Project) ItemVisible(c Item) bool {
	return c.Kind != MusicItem && !p.Track(c.Track).Hidden
}

func (p Project) Scene(frame int) []Layer {
	return p.SceneAt(float64(frame))
}

func (p Project) SceneAt(frame float64) []Layer {
	var layers []Layer
	makeLayer := func(c Item, at, mix float64, state TrackState) Layer {
		source := c.SourcePosition(at)
		if asset, ok := p.Asset(c.Asset); ok {
			source = max(0, min(math.Nextafter(float64(asset.Frames), 0), source))
		}
		return Layer{Item: c.Evaluated(at), Source: int(source), SourcePosition: source, Mix: mix, track: state, audio: p.ItemAudible(c)}
	}
	for track := range p.Lanes {
		c, ok := p.Hit(track, int(math.Floor(frame)))
		if !ok {
			continue
		}
		state := p.Track(track)
		at := frame - float64(c.Start)
		if track == 0 {
			if edge, ok := p.Transition(c.ID); ok && at < float64(edge.Frames) {
				left, _ := p.Item(edge.Left)
				alpha := min(1, at/float64(edge.Frames-1))
				layers = append(layers, makeLayer(left, float64(left.Duration)+at, 1-alpha, state), makeLayer(c, at, alpha, state))
				continue
			}
		}
		layers = append(layers, makeLayer(c, at, 1, state))
	}
	return layers
}

func (p Project) Transition(right int) (Transition, bool) {
	for _, t := range p.Transitions {
		if t.Right == right {
			return t, true
		}
	}
	return Transition{}, false
}

func (p Project) transitionLimit(left, right Item) int {
	if left.ID == 0 || right.ID == 0 || left.Track != 0 || right.Track != 0 || left.End() != right.Start ||
		left.Frozen || right.Frozen || left.Kind != "" || right.Kind != "" {
		return 0
	}
	limit := min(90, right.Duration)
	if limit < 2 {
		return 0
	}
	return limit
}

func (p Project) TransitionTail(right int) int {
	c, _ := p.Item(right)
	left, _ := p.Hit(0, c.Start-1)
	a, _ := p.Asset(left.Asset)
	return max(0, (a.Frames*100-left.SourceStart()+left.Speed()-1)/left.Speed()-left.Duration)
}

func (p Project) TransitionLimit(right int) int {
	c, _ := p.Item(right)
	left, _ := p.Hit(0, c.Start-1)
	return p.transitionLimit(left, c)
}

func (p Project) validateScene() error {
	switch p.Ratio {
	case "", Wide, Tall, Square, Classic:
	default:
		return apptext.Error("不支持此画幅")
	}
	seen := make(map[int]bool)
	for _, t := range p.Transitions {
		l, _ := p.Item(t.Left)
		r, _ := p.Item(t.Right)
		if seen[t.Right] || PresetIndex(TransitionKinds, t.Kind) < 0 || t.Frames < 2 || t.Frames > p.transitionLimit(l, r) {
			return apptext.Error("转场超出相邻素材余量")
		}
		seen[t.Right] = true
	}
	return nil
}

func (p *Project) pruneTransitions() {
	p.Transitions = slices.DeleteFunc(p.Transitions, func(t Transition) bool {
		l, _ := p.Item(t.Left)
		r, _ := p.Item(t.Right)
		return p.transitionLimit(l, r) < t.Frames
	})
}

func (h *History) SetRatio(r Ratio) bool {
	p := h.Project()
	p.Ratio = r
	return h.finish(p)
}

func (h *History) Style(id int, s Style, label string) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id {
			p.Items[i].Style = s
			p.Items[i].Text = label
			return h.finish(p)
		}
	}
	return false
}

func (h *History) Dissolve(right, frames int) bool {
	return h.SetTransition(right, frames, "")
}

func (h *History) SetTransition(right, frames int, kind string) bool {
	p := h.Project()
	r, ok := p.Item(right)
	if !ok {
		return false
	}
	left, _ := p.Hit(0, r.Start-1)
	if frames != 0 && (frames < 2 || frames > p.transitionLimit(left, r)) {
		return false
	}
	p.Transitions = slices.DeleteFunc(p.Transitions, func(t Transition) bool { return t.Right == right })
	if frames != 0 {
		p.Transitions = append(p.Transitions, Transition{Left: left.ID, Right: right, Frames: frames, Kind: kind})
	}
	return h.finish(p)
}

func (p Project) availableLane(kind ItemKind, at, duration int) int {
	for lane := 1; lane < MaxLanes; lane++ {
		if !p.Track(lane).Locked && p.compatibleTrack(lane, kind) && !p.overlaps(lane, at, at+duration) {
			return lane
		}
	}
	return 0
}

func (h *History) AddOverlay(kind ItemKind, label string, at int) (int, bool) {
	return h.AddStyledOverlay(kind, label, TextStyle{}, at)
}

func (h *History) AddStyledOverlay(kind ItemKind, label string, typography TextStyle, at int) (int, bool) {
	return h.addOverlay(kind, label, typography, "", at)
}

func (h *History) AddSticker(path string, at int) (int, bool) {
	return h.addOverlay(StickerItem, "", TextStyle{}, path, at)
}

func (h *History) addOverlay(kind ItemKind, label string, typography TextStyle, path string, at int) (int, bool) {
	p := h.Project()
	duration := 3 * FPS
	lane := p.availableLane(kind, at, duration)
	if lane == 0 {
		return 0, false
	}
	id := p.id()
	style := Style{Scale: 100, Opacity: 100, Saturation: 100, Gain: 100, Y: 27}
	if kind == StickerItem {
		style.Y = -22
		style.X = 26
		style.Color = 0xf4b740
	}
	asset := 0
	if path != "" {
		for _, a := range p.Assets {
			if a.Sticker && a.Path == path {
				asset = a.ID
				break
			}
		}
		if asset == 0 {
			asset = p.id()
			p.Assets = append(p.Assets, Asset{ID: asset, Path: path, Frames: 1, Sticker: true, Silent: true})
		}
	}
	p.Items = append(p.Items, Item{ID: id, Asset: asset, Kind: kind, Text: label, Track: lane, Start: at, Duration: duration, Style: style, Type: typography})
	p.Lanes = max(p.Lanes, lane+1)
	return id, h.finish(p)
}

func (h *History) AddMusic(a Asset, at int) (int, bool) {
	p := h.Project()
	lane := p.availableLane(MusicItem, at, a.Frames)
	if lane == 0 {
		return 0, false
	}
	a.ID, a.Audio = p.id(), true
	id := p.id()
	p.Assets = append(p.Assets, a)
	p.Items = append(p.Items, Item{ID: id, Asset: a.ID, Kind: MusicItem, Track: lane, Start: at, Duration: a.Frames})
	p.Lanes = max(p.Lanes, lane+1)
	return id, h.finish(p)
}

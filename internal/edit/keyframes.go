package edit

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"sort"
)

type Property string

const (
	KeyX           Property = "x"
	KeyY           Property = "y"
	KeyScale       Property = "scale"
	KeyRotation    Property = "rotation"
	KeyOpacity     Property = "opacity"
	KeyRadius      Property = "radius"
	KeyLight       Property = "light"
	KeySaturation  Property = "saturation"
	KeyGain        Property = "gain"
	KeyStrength    Property = "strength"
	KeyContrast    Property = "contrast"
	KeyTemperature Property = "temperature"
	KeyTint        Property = "tint"
	KeyHighlights  Property = "highlights"
	KeyShadows     Property = "shadows"
	KeySharpen     Property = "sharpen"
	KeyVignette    Property = "vignette"
	KeyMaskX       Property = "mask-x"
	KeyMaskY       Property = "mask-y"
	KeyMaskW       Property = "mask-width"
	KeyMaskH       Property = "mask-height"
	KeyMaskRotate  Property = "mask-rotation"
	KeyMaskFeather Property = "mask-feather"
	KeyMaskRound   Property = "mask-round"
)

type Easing string

const (
	Linear    Easing = ""
	EaseIn    Easing = "in"
	EaseOut   Easing = "out"
	EaseInOut Easing = "in-out"
)

type Keyframe struct {
	At    float64 `json:"at"`
	Value float64 `json:"value"`
	Ease  Easing  `json:"ease,omitempty"`
}

// Keyframes is immutable after publication in a project. Editing replaces
// the affected track, which keeps undo snapshots and render requests isolated.
type Keyframes struct {
	tracks map[Property][]Keyframe
}

func (k *Keyframes) MarshalJSON() ([]byte, error) { return json.Marshal(k.tracks) }
func (k *Keyframes) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &k.tracks)
}

func (c Item) PropertyRange(p Property) (lo, hi int, ok bool) {
	if key, ok := gradeKeys[p]; ok && c.Kind == "" {
		lo, hi = key.limits()
		return lo, hi, true
	}
	if p == KeyLUTStrength {
		return 0, 100, c.Kind == "" && c.Grade.LUT != ""
	}
	visual := c.Kind != MusicItem && c.Kind != EffectItem
	switch p {
	case KeyX, KeyY:
		return -200, 200, visual
	case KeyScale:
		return 10, 400, visual
	case KeyRotation:
		return -36000, 36000, visual
	case KeyOpacity:
		return 0, 100, visual
	case KeyRadius:
		return 0, 100, c.Kind == ""
	case KeyGain:
		return 0, 200, c.Kind == "" || c.Kind == MusicItem
	case KeyStrength:
		return 0, 100, c.Kind == "" || c.Kind == EffectItem
	case KeyLight, KeyContrast, KeyTemperature, KeyTint, KeyHighlights, KeyShadows:
		return -100, 100, c.Kind == ""
	case KeySaturation:
		return 0, 200, c.Kind == ""
	case KeySharpen, KeyVignette:
		return 0, 100, c.Kind == ""
	case KeyMaskX, KeyMaskY:
		return -100, 100, c.Kind == ""
	case KeyMaskW, KeyMaskH:
		return 1, 200, c.Kind == ""
	case KeyMaskRotate:
		return -360, 360, c.Kind == ""
	case KeyMaskFeather, KeyMaskRound:
		return 0, 100, c.Kind == ""
	}
	return 0, 0, false
}

func (c Item) KeyframesFor(p Property) []Keyframe {
	return slices.Clone(c.keyTrack(p))
}

func (c Item) keyTrack(p Property) []Keyframe {
	if c.Keys == nil {
		return nil
	}
	return c.Keys.tracks[p]
}

func (c Item) KeyframeTimes() []float64 {
	if c.Keys == nil {
		return nil
	}
	var times []float64
	for _, track := range c.Keys.tracks {
		for _, k := range track {
			if k.At >= 0 && k.At < float64(c.Duration) {
				times = append(times, k.At)
			}
		}
	}
	slices.Sort(times)
	return slices.Compact(times)
}

func (c Item) ValueAt(p Property, at float64) float64 {
	keys := c.keyTrack(p)
	if len(keys) == 0 {
		var value float64
		c.Style = c.Appearance()
		c.property(p, func(field *int) { value = float64(*field) }, func(field *float64) { value = *field })
		return value
	}
	i := sort.Search(len(keys), func(i int) bool { return keys[i].At > at })
	switch i {
	case 0:
		return keys[0].Value
	case len(keys):
		return keys[i-1].Value
	}
	a, b := keys[i-1], keys[i]
	t := (at - a.At) / (b.At - a.At)
	switch a.Ease {
	case EaseIn:
		t *= t
	case EaseOut:
		t = t * (2 - t)
	case EaseInOut:
		t = t * t * (3 - 2*t)
	}
	return a.Value + (b.Value-a.Value)*t
}

func (c *Item) property(p Property, integer func(*int), decimal func(*float64)) {
	if key, ok := gradeKeys[p]; ok {
		integer(key.field(&c.Grade))
		return
	}
	switch p {
	case KeyLUTStrength:
		integer(&c.Grade.Strength)
	case KeyX:
		integer(&c.Style.X)
	case KeyY:
		integer(&c.Style.Y)
	case KeyScale:
		integer(&c.Style.Scale)
	case KeyRotation:
		decimal(&c.Look.Rotation)
	case KeyOpacity:
		integer(&c.Style.Opacity)
	case KeyRadius:
		integer(&c.Style.Radius)
	case KeyLight:
		integer(&c.Style.Light)
	case KeySaturation:
		integer(&c.Style.Saturation)
	case KeyGain:
		integer(&c.Style.Gain)
	case KeyStrength:
		integer(&c.Look.Strength)
	case KeyContrast:
		integer(&c.Look.Contrast)
	case KeyTemperature:
		integer(&c.Look.Temperature)
	case KeyTint:
		integer(&c.Look.Tint)
	case KeyHighlights:
		integer(&c.Look.Highlights)
	case KeyShadows:
		integer(&c.Look.Shadows)
	case KeySharpen:
		integer(&c.Look.Sharpen)
	case KeyVignette:
		integer(&c.Look.Vignette)
	case KeyMaskX:
		integer(&c.Mask.X)
	case KeyMaskY:
		integer(&c.Mask.Y)
	case KeyMaskW:
		integer(&c.Mask.Width)
	case KeyMaskH:
		integer(&c.Mask.Height)
	case KeyMaskRotate:
		integer(&c.Mask.Rotation)
	case KeyMaskFeather:
		integer(&c.Mask.Feather)
	case KeyMaskRound:
		integer(&c.Mask.Round)
	}
}

func (c Item) Evaluated(at float64) Item {
	if c.Keys != nil {
		c.Style = c.Appearance()
		for p := range c.Keys.tracks {
			value := c.ValueAt(p, at)
			c.property(p, func(field *int) { *field = int(math.Round(value)) }, func(field *float64) { *field = value })
		}
	}
	return c
}

func (c Item) validKeyframe(p Property, k Keyframe) bool {
	lo, hi, ok := c.PropertyRange(p)
	return ok && !math.IsNaN(k.At) && !math.IsInf(k.At, 0) &&
		k.Value >= float64(lo) && k.Value <= float64(hi) &&
		(k.Ease == Linear || k.Ease == EaseIn || k.Ease == EaseOut || k.Ease == EaseInOut)
}

func (c Item) keyframesValid() bool {
	if c.Keys == nil {
		return true
	}
	for property, keys := range c.Keys.tracks {
		if len(keys) == 0 || len(keys) > 10000 {
			return false
		}
		for i, k := range keys {
			if !c.validKeyframe(property, k) || i > 0 && keys[i-1].At >= k.At {
				return false
			}
		}
	}
	return true
}

func (h *History) SetKeyframe(id int, property Property, at, value float64, ease Easing) bool {
	k := Keyframe{At: at, Value: value, Ease: ease}
	return h.editKeyframe(id, property, at, &k)
}

func (h *History) DeleteKeyframe(id int, property Property, at float64) bool {
	return h.editKeyframe(id, property, at, nil)
}

func (h *History) editKeyframe(id int, property Property, at float64, key *Keyframe) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID != id || !(at >= 0 && at < float64(c.Duration)) || key != nil && !c.validKeyframe(property, *key) {
			continue
		}
		if !c.storeKeyframe(property, at, key) {
			return false
		}
		p.Items[i] = c
		return h.finish(p)
	}
	return false
}

func (c *Item) storeKeyframe(property Property, at float64, key *Keyframe) bool {
	track := slices.Clone(c.keyTrack(property))
	n := sort.Search(len(track), func(i int) bool { return track[i].At >= at })
	switch {
	case n < len(track) && track[n].At == at:
		if key != nil {
			if track[n] == *key {
				return false
			}
			track[n] = *key
		} else {
			track = slices.Delete(track, n, n+1)
		}
	case key != nil:
		track = slices.Insert(track, n, *key)
	default:
		return false
	}
	tracks := make(map[Property][]Keyframe)
	if c.Keys != nil {
		maps.Copy(tracks, c.Keys.tracks)
	}
	if len(track) == 0 {
		delete(tracks, property)
	} else {
		tracks[property] = track
	}
	c.Keys = nil
	if len(tracks) > 0 {
		c.Keys = &Keyframes{tracks: tracks}
	}
	return true
}

func (c *Item) setAnimatedValue(property Property, at, value float64) {
	track := c.keyTrack(property)
	if len(track) == 0 || at < 0 || at >= float64(c.Duration) {
		c.property(property, func(f *int) { *f = int(math.Round(value)) }, func(f *float64) { *f = value })
		return
	}
	k := Keyframe{At: at, Value: value}
	i := sort.Search(len(track), func(i int) bool { return track[i].At >= at })
	// The playhead is on the draft grid. Retime may place a nearby knot
	// between two ticks, so use the same snapped point as the inspector.
	best := math.Inf(1)
	for _, n := range []int{i - 1, i} {
		if n >= 0 && n < len(track) && track[n].At >= 0 && track[n].At < float64(c.Duration) &&
			math.Round(track[n].At) == at && math.Abs(track[n].At-at) < best {
			k.At, k.Ease, best = track[n].At, track[n].Ease, math.Abs(track[n].At-at)
		}
	}
	c.storeKeyframe(property, k.At, &k)
}

func (c Item) WithTransformAt(at float64, style Style, rotation float64) Item {
	before := c.Evaluated(at)
	c.Style = c.Appearance()
	for _, field := range []struct {
		property Property
		old, new float64
	}{
		{KeyX, float64(before.Style.X), float64(style.X)},
		{KeyY, float64(before.Style.Y), float64(style.Y)},
		{KeyScale, float64(before.Appearance().Scale), float64(style.Scale)},
		{KeyRotation, before.Look.Rotation, rotation},
	} {
		if field.old != field.new {
			c.setAnimatedValue(field.property, at, field.new)
		}
	}
	return c
}

func (h *History) SetTransformAt(id int, at float64, style Style, rotation float64) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id {
			p.Items[i] = c.WithTransformAt(at, style, rotation)
			return h.finish(p)
		}
	}
	return false
}

// An edit keeps knots outside the trimmed range so a split through an eased
// segment still evaluates the same curve on both sides of the cut.
func (c *Item) mapKeyframes(shift, scale float64) {
	if c.Keys == nil || shift == 0 && scale == 1 {
		return
	}
	tracks := make(map[Property][]Keyframe, len(c.Keys.tracks))
	for property, track := range c.Keys.tracks {
		keys := slices.Clone(track)
		for i := range keys {
			keys[i].At = (keys[i].At + shift) * scale
		}
		tracks[property] = keys
	}
	c.Keys = &Keyframes{tracks: tracks}
}

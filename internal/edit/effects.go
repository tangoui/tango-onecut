package edit

import (
	"math"
	"slices"
)

const EffectItem ItemKind = "effect"

type Animation struct {
	Kind   string
	Frames int
}

type Look struct {
	Rotation                                 float64
	FlipX, FlipY                             bool
	CropLeft, CropTop, CropRight, CropBottom int
	Blend                                    string
	In, Out, Loop                            Animation
	Contrast, Temperature, Tint              int
	Highlights, Shadows, Sharpen, Vignette   int
	Filter                                   string
	Strength                                 int
}

type Preset struct{ ID, Name string }

var BlendModes = []Preset{
	{"", "正常"}, {"screen", "滤色"}, {"multiply", "正片叠底"},
	{"overlay", "叠加"}, {"lighten", "变亮"}, {"darken", "变暗"},
}

var Animations = []Preset{
	{"", "无"}, {"fade", "渐变"}, {"zoom", "缩放"}, {"slide", "滑动"}, {"spin", "旋转"},
	{"bounce", "弹跳"}, {"blink", "闪烁"}, {"swing", "摇摆"},
}

var TextAnimations = append(slices.Clone(Animations), Preset{"typewriter", "打字机"}, Preset{"pop", "逐字弹入"})

var Filters = []Preset{
	{"", "原色"}, {"mono", "黑白"}, {"warm", "暖色"}, {"cool", "冷调"},
	{"sepia", "复古"}, {"vivid", "鲜明"}, {"muted", "柔和"}, {"matte", "褪色"},
	{"teal", "青橙"}, {"rose", "玫瑰"}, {"amber", "琥珀"}, {"night", "夜色"}, {"silver", "银盐"},
}

var Effects = []Preset{
	{"blur", "模糊"}, {"mosaic", "马赛克"}, {"vignette", "暗角"},
	{"letterbox", "电影宽屏"}, {"flash", "闪光"}, {"shake", "抖动"},
	{"fringe", "色差"}, {"grain", "老电影颗粒"},
}

var TransitionKinds = []Preset{
	{"", "叠化"}, {"push", "推"}, {"wipe-left", "向左擦除"}, {"wipe-right", "向右擦除"},
	{"wipe-up", "向上擦除"}, {"wipe-down", "向下擦除"}, {"zoom", "缩放"},
	{"white", "闪白"}, {"black", "闪黑"}, {"blur", "模糊"},
}

func PresetIndex(presets []Preset, id string) int {
	return slices.IndexFunc(presets, func(p Preset) bool { return p.ID == id })
}

func (a Animation) valid() bool {
	return a.Kind == "" && a.Frames == 0 ||
		a.Kind != "" && PresetIndex(TextAnimations, a.Kind) > 0 && a.Frames >= 2 && a.Frames <= 300
}

func (a Animation) glyph() bool { return a.Kind == "typewriter" || a.Kind == "pop" }

func (l Look) valid() bool {
	return l.Rotation >= -36000 && l.Rotation <= 36000 &&
		l.CropLeft >= 0 && l.CropLeft < 100 && l.CropRight >= 0 && l.CropRight < 100-l.CropLeft &&
		l.CropTop >= 0 && l.CropTop < 100 && l.CropBottom >= 0 && l.CropBottom < 100-l.CropTop &&
		PresetIndex(BlendModes, l.Blend) >= 0 && l.In.valid() && l.Out.valid() && l.Loop.valid() &&
		l.Contrast >= -100 && l.Contrast <= 100 && l.Temperature >= -100 && l.Temperature <= 100 &&
		l.Tint >= -100 && l.Tint <= 100 && l.Highlights >= -100 && l.Highlights <= 100 &&
		l.Shadows >= -100 && l.Shadows <= 100 && l.Sharpen >= 0 && l.Sharpen <= 100 &&
		l.Vignette >= 0 && l.Vignette <= 100 && l.Strength >= 0 && l.Strength <= 100 &&
		PresetIndex(Filters, l.Filter) >= 0
}

type Motion struct {
	X, Y, Scale, Opacity, Rotation float64
	Reveal, Pop                    float64
}

func (c Item) Motion(frame int) Motion {
	return c.MotionAt(float64(frame))
}

func (c Item) MotionAt(frame float64) Motion {
	m := Motion{Scale: 1, Opacity: 1, Rotation: c.Look.Rotation, Reveal: 1, Pop: 1}
	at := max(0, min(float64(c.Duration-1), frame-float64(c.Start)))
	apply := func(a Animation, progress, direction float64, loop bool) {
		switch a.Kind {
		case "fade":
			m.Opacity *= progress
		case "zoom":
			m.Scale *= .55 + .45*progress
		case "slide":
			m.X += direction * (1 - progress)
		case "typewriter":
			m.Reveal = min(m.Reveal, progress)
		case "pop":
			m.Pop = min(m.Pop, progress)
		case "bounce":
			m.Y -= .12 * math.Abs(math.Sin(progress*math.Pi*2)) * (1 - .5*progress)
		case "blink":
			m.Opacity *= .2 + .8*math.Abs(math.Cos(progress*2*math.Pi))
		case "swing":
			m.Rotation += 15 * math.Sin(progress*2*math.Pi)
		case "spin":
			if loop {
				m.Rotation += 360 * progress
			} else {
				m.Rotation += direction * 120 * (1 - progress)
			}
		}
	}
	if c.Look.In.Frames > 0 {
		apply(c.Look.In, min(1, float64(at)/float64(max(1, min(c.Duration-1, c.Look.In.Frames)))), -1, false)
	}
	if c.Look.Out.Frames > 0 {
		apply(c.Look.Out, min(1, (float64(c.Duration-1)-at)/float64(max(1, min(c.Duration-1, c.Look.Out.Frames)))), 1, false)
	}
	if a := c.Look.Loop; a.Frames > 0 {
		p := math.Mod(at, float64(a.Frames)) / float64(a.Frames)
		switch a.Kind {
		case "fade", "zoom", "slide":
			p = 1 - .35*math.Sin(math.Pi*p)*math.Sin(math.Pi*p)
		}
		apply(a, p, 1, true)
	}
	return m
}

// Source time is measured in hundredths of a frame so trims and splits preserve
// the fractional phase of the original sampling grid.
func (c Item) Speed() int {
	if c.Rate == 0 {
		return 100
	}
	return c.Rate
}

func (c Item) SourceStart() int { return c.In*100 + c.Phase }

func (c Item) SourceSpan() int {
	if c.Span != 0 {
		return c.Span
	}
	return c.Duration * c.Speed()
}

func (c Item) SourceAt(offset int) int {
	return int(c.SourcePosition(float64(offset)))
}

func (c Item) SourcePosition(offset float64) float64 {
	if c.Frozen {
		return float64(c.In)
	}
	travel := c.SourceTravel(offset)
	if offset < float64(c.Duration) {
		travel = min(travel, math.Nextafter(float64(c.SourceSpan())/100, 0))
	}
	if c.Reversed {
		upper := float64(c.SourceStart()+c.SourceSpan()) / 100
		return math.Nextafter(upper-travel, math.Inf(-1))
	}
	return float64(c.SourceStart())/100 + travel
}

func (c *Item) setSource(start, span int) {
	c.In, c.Phase = start/100, start%100
	c.Span = span
	if c.Curve == nil && span == c.Duration*c.Speed() {
		c.Span = 0
	}
}

func (c Item) rateValid() bool {
	if c.Reversed && !c.canRetime() {
		return false
	}
	if c.Curve != nil {
		from, to := c.curveWindow()
		return c.canRetime() && c.Curve.valid() && from >= -MaxFrames && from < to && to <= MaxFrames &&
			c.Rate == 0 && c.Phase >= 0 && c.Phase < 100 && c.Span > 0
	}
	if c.CurveFrom != 0 || c.CurveTo != 0 {
		return false
	}
	if c.Rate == 0 && c.Phase == 0 && c.Span == 0 {
		return true
	}
	return !c.Frozen && (c.Kind == "" || c.Kind == MusicItem) &&
		c.Speed() >= 10 && c.Speed() <= 1000 && c.Phase >= 0 && c.Phase < 100 &&
		c.SourceSpan() > (c.Duration-1)*c.Speed() && c.SourceSpan() <= c.Duration*c.Speed()
}

func (h *History) SetSpeed(id, speed int) bool {
	return speed >= 10 && speed <= 1000 && h.changePlayback(id, func(c *Item) { c.setSpeed(speed) })
}

func (c *Item) setSpeed(speed int) {
	if c.Curve == nil && c.Speed() == speed {
		return
	}
	span := c.SourceSpan()
	duration := (span + speed - 1) / speed
	if c.Curve == nil {
		c.mapKeyframes(0, float64(c.Speed())/float64(speed))
	} else {
		c.mapKeyframes(0, float64(duration)/float64(c.Duration))
	}
	c.Curve, c.CurveFrom, c.CurveTo, c.Rate, c.Duration = nil, 0, 0, speed, duration
	if speed == 100 {
		c.Rate = 0
	}
	c.setSource(c.SourceStart(), span)
}

func (h *History) SetLook(id int, look Look, speed int) bool {
	c, ok := h.current.Item(id)
	return ok && h.SetAppearance(id, c.Appearance(), c.Text, look, speed)
}

func (h *History) SetAppearance(id int, style Style, label string, look Look, speed int) bool {
	c, ok := h.current.Item(id)
	return ok && h.SetTypography(id, style, label, look, speed, c.Type)
}

func (h *History) SetTypography(id int, style Style, label string, look Look, speed int, typography TextStyle) bool {
	if speed < 10 || speed > 1000 {
		return false
	}
	p := h.Project()
	for i, c := range p.Items {
		if c.ID != id {
			continue
		}
		c.Style, c.Text, c.Look, c.Type = style, label, look, typography
		if c.Speed() != speed {
			if c.Frozen || (c.Kind != "" && c.Kind != MusicItem) {
				return false
			}
			c.setSpeed(speed)
		}
		p.Items[i] = c
		return h.finish(p)
	}
	return false
}

func (h *History) AddEffect(kind string, at int) (int, bool) {
	p := h.Project()
	duration := min(3*FPS, p.Length()-at)
	if at < 0 || duration <= 0 || PresetIndex(Effects, kind) < 0 {
		return 0, false
	}
	for lane := 1; lane < MaxLanes; lane++ {
		if p.Track(lane).Locked || !p.compatibleTrack(lane, EffectItem) || p.overlaps(lane, at, at+duration) {
			continue
		}
		id := p.id()
		p.Items = append(p.Items, Item{ID: id, Track: lane, Start: at, Duration: duration, Kind: EffectItem,
			Text: kind, Look: Look{Strength: 100}})
		p.Lanes = max(p.Lanes, lane+1)
		return id, h.finish(p)
	}
	return 0, false
}

func (h *History) SetEffect(id, duration, strength int) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Kind == EffectItem {
			p.Items[i].Duration, p.Items[i].Look.Strength = duration, strength
			return h.finish(p)
		}
	}
	return false
}

package edit

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"strings"
)

const KeyLUTStrength Property = "grade-lut-strength"

type gradeKey struct {
	curve       bool
	channel, pt int
	y           bool
}

func GradeHSLKey(band, component int) Property {
	return Property(fmt.Sprintf("grade-hsl-%d-%d", band, component))
}

func GradeCurveKey(channel, point int, y bool) Property {
	axis := "x"
	if y {
		axis = "y"
	}
	return Property(fmt.Sprintf("grade-curve-%d-%d-%s", channel, point, axis))
}

var gradeKeys = func() map[Property]gradeKey {
	keys := make(map[Property]gradeKey)
	for band := range 8 {
		for component := range 3 {
			keys[GradeHSLKey(band, component)] = gradeKey{channel: band, pt: component}
		}
	}
	for channel := range 4 {
		for pt := range 5 {
			keys[GradeCurveKey(channel, pt, true)] = gradeKey{curve: true, channel: channel, pt: pt, y: true}
			if pt > 0 && pt < 4 {
				keys[GradeCurveKey(channel, pt, false)] = gradeKey{curve: true, channel: channel, pt: pt}
			}
		}
	}
	return keys
}()

func (k gradeKey) limits() (int, int) {
	if k.curve {
		if k.y {
			return 0, 1000
		}
		return GradePointXRange(k.pt)
	}
	if k.pt == 0 {
		return -180, 180
	}
	return -100, 100
}

func (k gradeKey) field(g *Grade) *int {
	if !k.curve {
		return &g.HSL[k.channel][k.pt]
	}
	p := &g.Curves[k.channel][k.pt]
	*p = g.Point(k.channel, k.pt)
	if k.y {
		return &p.Y
	}
	return &p.X
}

type CurvePoint struct{ X, Y int }

type Grade struct {
	HSL      [8][3]int        `json:"hsl,omitzero"`
	Curves   [4][5]CurvePoint `json:"curves,omitzero"`
	LUT      string           `json:"lut,omitempty"`
	Strength int              `json:"strength,omitempty"`
}

func (g Grade) Active() bool {
	return g.HSL != ([8][3]int{}) || g.Curves != ([4][5]CurvePoint{}) || g.LUT != "" && g.Strength > 0
}

func (g Grade) Point(channel, i int) CurvePoint {
	p := g.Curves[channel][i]
	if p == (CurvePoint{}) {
		return CurvePoint{i * 250, i * 250}
	}
	return p
}

func GradePointXRange(i int) (int, int) {
	switch i {
	case 0, 4:
		return i * 250, i * 250
	default:
		return (i-1)*333 + 1, i * 333
	}
}

func (g Grade) valid() bool {
	if g.Strength < 0 || g.Strength > 100 || g.Strength != 0 && g.LUT == "" ||
		g.LUT != "" && (!strings.EqualFold(filepath.Ext(g.LUT), ".cube") || strings.ContainsRune(g.LUT, 0) || len(g.LUT) > 4096) {
		return false
	}
	for _, band := range g.HSL {
		if band[0] < -180 || band[0] > 180 || band[1] < -100 || band[1] > 100 || band[2] < -100 || band[2] > 100 {
			return false
		}
	}
	for channel := range g.Curves {
		for i := range g.Curves[channel] {
			p := g.Point(channel, i)
			low, high := GradePointXRange(i)
			if p.X < low || p.X > high || p.Y < 0 || p.Y > 1000 {
				return false
			}
		}
	}
	return true
}

func (g Grade) Apply(r, green, b float32, lut *Cube) (float32, float32, float32) {
	if g.HSL != ([8][3]int{}) {
		r, green, b = g.applyHSL(r, green, b)
	}
	if g.Curves != ([4][5]CurvePoint{}) {
		r, green, b = g.curve(1, g.curve(0, r)), g.curve(2, g.curve(0, green)), g.curve(3, g.curve(0, b))
	}
	if lut != nil && g.Strength > 0 {
		rgb := lut.Sample([3]float32{r, green, b})
		a := float32(g.Strength) / 100
		r, green, b = r+(rgb[0]-r)*a, green+(rgb[1]-green)*a, b+(rgb[2]-b)*a
	}
	return unit(r), unit(green), unit(b)
}

func (g Grade) curve(channel int, x float32) float32 {
	x *= 1000
	a := g.Point(channel, 0)
	for i := 1; i < 5; i++ {
		b := g.Point(channel, i)
		if x <= float32(b.X) {
			return (float32(a.Y) + (x-float32(a.X))*float32(b.Y-a.Y)/float32(b.X-a.X)) / 1000
		}
		a = b
	}
	return float32(a.Y) / 1000
}

func (g Grade) applyHSL(r, green, b float32) (float32, float32, float32) {
	lo, hi := min(r, green, b), max(r, green, b)
	d := hi - lo
	if d == 0 {
		return r, green, b
	}
	light := (hi + lo) * .5
	sat := d / (1 - abs32(2*light-1))
	hue := (r-green)/d + 4
	if hi == r {
		hue = (green - b) / d
	} else if hi == green {
		hue = (b-r)/d + 2
	}
	hue = wrapHue(hue * 60)
	centers := [9]float32{0, 30, 60, 120, 180, 240, 275, 315, 360}
	band := 0
	for hue >= centers[band+1] {
		band++
	}
	t := (hue - centers[band]) / (centers[band+1] - centers[band])
	t = t * t * (3 - 2*t)
	delta := func(i int) float32 { return float32(g.HSL[band][i])*(1-t) + float32(g.HSL[(band+1)%8][i])*t }
	hue = wrapHue(hue + delta(0))
	sat = unit(sat * (1 + delta(1)/100))
	light = unit(light + delta(2)/100*sat)
	chroma := (1 - abs32(2*light-1)) * sat
	x := chroma * (1 - abs32(float32(math.Mod(float64(hue/60), 2))-1))
	m := light - chroma*.5
	switch int(hue / 60) {
	case 0:
		return chroma + m, x + m, m
	case 1:
		return x + m, chroma + m, m
	case 2:
		return m, chroma + m, x + m
	case 3:
		return m, x + m, chroma + m
	case 4:
		return x + m, m, chroma + m
	default:
		return chroma + m, m, x + m
	}
}

func wrapHue(h float32) float32 {
	wrapped := h - float32(math.Floor(float64(h)/360))*360
	if wrapped >= 360 {
		return 0
	}
	return wrapped
}

func abs32(n float32) float32 { return max(n, -n) }
func unit(n float32) float32  { return max(0, min(1, n)) }

func (h *History) SetGrade(id int, grade Grade) bool {
	if !grade.valid() {
		return false
	}
	p := h.Project()
	for i, item := range p.Items {
		if item.ID == id && item.Kind == "" && !p.Track(item.Track).Locked {
			p.Items[i].Grade = grade
			if grade.LUT == "" && len(item.keyTrack(KeyLUTStrength)) > 0 {
				keys := maps.Clone(item.Keys.tracks)
				delete(keys, KeyLUTStrength)
				p.Items[i].Keys = nil
				if len(keys) > 0 {
					p.Items[i].Keys = &Keyframes{tracks: keys}
				}
			}
			return h.finish(p)
		}
	}
	return false
}

func (c Item) WithGradePointAt(at float64, channel, point int, p CurvePoint) Item {
	if channel < 0 || channel >= len(c.Grade.Curves) || point < 0 || point >= len(c.Grade.Curves[channel]) {
		return c
	}
	lo, hi := GradePointXRange(point)
	if p.X < lo || p.X > hi || p.Y < 0 || p.Y > 1000 {
		return c
	}
	if point > 0 && point < 4 {
		c.setAnimatedValue(GradeCurveKey(channel, point, false), at, float64(p.X))
	}
	c.setAnimatedValue(GradeCurveKey(channel, point, true), at, float64(p.Y))
	return c
}

func (h *History) SetGradePoint(id int, at float64, channel, point int, value CurvePoint) bool {
	p := h.Project()
	for i, item := range p.Items {
		if item.ID == id && item.Kind == "" && !p.Track(item.Track).Locked {
			p.Items[i] = item.WithGradePointAt(at, channel, point, value)
			return h.finish(p)
		}
	}
	return false
}

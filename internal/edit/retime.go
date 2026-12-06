package edit

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
)

type SpeedPoint struct {
	At   float64 `json:"at"`
	Rate int     `json:"rate"`
}

// SpeedCurve stores percentage rates on a normalized playback clock.
// Between points the rate is linear, so source time is its integral.
type SpeedCurve struct {
	points []SpeedPoint
}

func (s *SpeedCurve) MarshalJSON() ([]byte, error) { return json.Marshal(s.points) }
func (s *SpeedCurve) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &s.points)
}

func (s *SpeedCurve) valid() bool {
	if len(s.points) < 2 || len(s.points) > 32 || s.points[0].At != 0 || s.points[len(s.points)-1].At != 1 {
		return false
	}
	for i, p := range s.points {
		if p.Rate < 10 || p.Rate > 1000 || math.IsNaN(p.At) || i > 0 && p.At <= s.points[i-1].At {
			return false
		}
	}
	return true
}

func (s *SpeedCurve) integral(t float64) float64 {
	if t <= 0 {
		return t * float64(s.points[0].Rate)
	}
	var area float64
	for i := 1; i < len(s.points); i++ {
		a, b := s.points[i-1], s.points[i]
		width := min(t, b.At) - a.At
		rate := float64(a.Rate) + float64(b.Rate-a.Rate)*width/(b.At-a.At)
		area += width * (float64(a.Rate) + rate) / 2
		if t <= b.At {
			return area
		}
	}
	return area + (t-1)*float64(s.points[len(s.points)-1].Rate)
}

func (s *SpeedCurve) rateAt(t float64) float64 {
	for i := 1; i < len(s.points); i++ {
		a, b := s.points[i-1], s.points[i]
		if t <= b.At {
			return float64(a.Rate) + float64(b.Rate-a.Rate)*max(0, t-a.At)/(b.At-a.At)
		}
	}
	return float64(s.points[len(s.points)-1].Rate)
}

func (c Item) SpeedPoints() []SpeedPoint {
	if c.Curve == nil {
		return nil
	}
	from, to := c.curveWindow()
	points := []SpeedPoint{{0, int(math.Round(c.Curve.rateAt(from)))}}
	for _, p := range c.Curve.points {
		if from < p.At && p.At < to {
			points = append(points, SpeedPoint{(p.At - from) / (to - from), p.Rate})
		}
	}
	return append(points, SpeedPoint{1, int(math.Round(c.Curve.rateAt(to)))})
}

func (c Item) curveWindow() (float64, float64) {
	if c.CurveFrom == 0 && c.CurveTo == 0 {
		return 0, 1
	}
	return c.CurveFrom, c.CurveTo
}

func (c Item) trimPlayback(left bool, edge, sourceFrames int) (Item, int) {
	from, to := 0, c.Duration
	before, after := c.SourceStart(), sourceFrames*100-c.SourceStart()-c.SourceSpan()
	if c.Reversed {
		before, after = after, before
	}
	if left {
		from = min(edge-c.Start, c.Duration-1)
		if from < 0 {
			from = -sort.Search(-from, func(i int) bool {
				return int(math.Round(-c.SourceTravel(-float64(i+1))*100)) > before
			})
		}
	} else {
		to = max(1, min(edge, MaxFrames)-c.Start)
		if to > c.Duration {
			to = c.Duration + sort.Search(to-c.Duration, func(i int) bool {
				return int(math.Round(c.SourceTravel(float64(c.Duration+i+1))*100))-c.SourceSpan() > after
			})
		}
	}
	return c.playbackWindow(from, to), from
}

// SourceTravel reports the distance from the playback start in source frames.
// Offsets beyond the clip extend the endpoint rate for transition handles.
func (c Item) SourceTravel(at float64) float64 {
	if c.Curve == nil {
		return at * float64(c.Speed()) / 100
	}
	from, to := c.curveWindow()
	startArea, endArea := c.Curve.integral(from), c.Curve.integral(to)
	clock := from + (to-from)*at/float64(c.Duration)
	return float64(c.SourceSpan()) / 100 * (c.Curve.integral(clock) - startArea) / (endArea - startArea)
}

func (c Item) playbackWindow(from, to int) Item {
	start, end := c.SourceStart(), c.SourceStart()+c.SourceSpan()
	usedAt := func(at int) int {
		if at == c.Duration {
			return c.SourceSpan()
		}
		return int(math.Round(c.SourceTravel(float64(at)) * 100))
	}
	first, last := usedAt(from), usedAt(to)
	if c.Curve != nil {
		a, b := c.curveWindow()
		c.CurveFrom = a + (b-a)*float64(from)/float64(c.Duration)
		c.CurveTo = a + (b-a)*float64(to)/float64(c.Duration)
	}
	c.Duration = to - from
	if c.Reversed {
		c.setSource(end-last, last-first)
	} else {
		c.setSource(start+first, last-first)
	}
	return c
}

func (c Item) canRetime() bool {
	return !c.Frozen && (c.Kind == "" || c.Kind == MusicItem)
}

func (h *History) SetReverse(id int, reverse bool) bool {
	return h.changePlayback(id, func(c *Item) { c.Reversed = reverse })
}

func (h *History) SetSpeedCurve(id int, points []SpeedPoint) bool {
	curve := &SpeedCurve{points: slices.Clone(points)}
	if !curve.valid() {
		return false
	}
	return h.changePlayback(id, func(c *Item) {
		span, duration := c.SourceSpan(), c.Duration
		c.Curve, c.CurveFrom, c.CurveTo, c.Rate = curve, 0, 0, 0
		c.Duration = int(math.Ceil(float64(span) / curve.integral(1)))
		c.setSource(c.SourceStart(), span)
		c.mapKeyframes(0, float64(c.Duration)/float64(duration))
	})
}

func (h *History) changePlayback(id int, change func(*Item)) bool {
	p := h.Project()
	for i, item := range p.Items {
		if item.ID == id && item.canRetime() {
			change(&item)
			p.Items[i] = item
			return h.finish(p)
		}
	}
	return false
}

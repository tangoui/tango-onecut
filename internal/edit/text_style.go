package edit

import "strings"

// Sizes are in pixels at a 1080-pixel short edge. Colors are straight ARGB.
// A zero value uses the appearance of drafts before version 7.
type TextStyle struct {
	Font                         string
	Size, Tracking, LineSpacing  int
	Align                        string
	Bold, Italic, Underline      bool
	Fill, Gradient, Stroke       uint32
	Shadow, Background           uint32
	StrokeWidth                  int
	ShadowX, ShadowY, ShadowBlur int
	Corner, Padding              int
}

func DefaultTextStyle(color uint32) TextStyle {
	if color == 0 {
		color = 0xffffff
	}
	return TextStyle{Size: 82, Bold: true, Fill: color | 0xff000000, Stroke: 0xc8000000, StrokeWidth: 2}
}

func (s TextStyle) Valid() bool {
	return s == (TextStyle{}) || (s.Size >= 12 && s.Size <= 240 &&
		len(s.Font) <= 256 && !strings.ContainsAny(s.Font, "\r\n\x00") &&
		s.Tracking >= -8 && s.Tracking <= 72 && s.LineSpacing >= -30 && s.LineSpacing <= 160 &&
		(s.Align == "" || s.Align == "left" || s.Align == "center" || s.Align == "right") &&
		s.StrokeWidth >= 0 && s.StrokeWidth <= 24 && s.ShadowX >= -48 && s.ShadowX <= 48 &&
		s.ShadowY >= -48 && s.ShadowY <= 48 && s.ShadowBlur >= 0 && s.ShadowBlur <= 48 &&
		s.Corner >= 0 && s.Corner <= 100 && s.Padding >= 0 && s.Padding <= 100)
}

func (c Item) Typography() TextStyle {
	if c.Type == (TextStyle{}) {
		return DefaultTextStyle(c.Appearance().Color)
	}
	return c.Type
}

type CaptionStyle struct {
	Text TextStyle
	X, Y int
}

func DefaultCaptionStyle() CaptionStyle {
	return CaptionStyle{Text: DefaultTextStyle(0), Y: 37}
}

func (s CaptionStyle) valid() bool {
	return s == (CaptionStyle{}) || s.Text != (TextStyle{}) && s.Text.Valid() &&
		s.X >= -100 && s.X <= 100 && s.Y >= -100 && s.Y <= 100
}

func (p Project) CaptionAppearance(c Caption) CaptionStyle {
	if c.Style != (CaptionStyle{}) {
		return c.Style
	}
	if p.CaptionStyle != (CaptionStyle{}) {
		return p.CaptionStyle
	}
	return DefaultCaptionStyle()
}

// SetCaptionStyle optionally clears local overrides in the same undo step.
func (h *History) SetCaptionStyle(style CaptionStyle, applyAll bool) bool {
	p := h.Project()
	if p.Track(CaptionTrack).Locked || !style.valid() {
		return false
	}
	changed := p.CaptionStyle != style
	p.CaptionStyle = style
	if applyAll {
		for i := range p.Captions {
			changed = changed || p.Captions[i].Style != (CaptionStyle{})
			p.Captions[i].Style = CaptionStyle{}
		}
	}
	if changed {
		h.commit(p)
	}
	return changed
}

type TextPreset struct {
	ID, Name, Text string
	Style          TextStyle
}

const (
	BundledSans      = "OneCut Sans SC"
	BundledDisplay   = "Pacifico"
	BundledCondensed = "Bebas Neue"
)

func wordArt(id, name string, fill, gradient, stroke, shadow, background uint32) TextPreset {
	return TextPreset{id, name, name, TextStyle{
		Font: BundledSans, Size: 82, Bold: true, Align: "center", Fill: fill, Gradient: gradient,
		Stroke: stroke, StrokeWidth: 4, Shadow: shadow, ShadowY: 5, ShadowBlur: 8,
		Background: background, Corner: 16, Padding: 14,
	}}
}

var WordArt = []TextPreset{
	wordArt("sunrise", "日出", 0xfffff296, 0xffff6a40, 0xff692932, 0xa054142b, 0),
	wordArt("ice", "冰川", 0xfff1ffff, 0xff54d6ff, 0xff1546a0, 0x8047bbff, 0),
	wordArt("lime", "青柠", 0xffe2ff6e, 0xff61d92c, 0xff233911, 0, 0),
	wordArt("peach", "蜜桃", 0xfffff0e1, 0xffff94a4, 0xff9a3764, 0x80401030, 0),
	wordArt("noir", "默片", 0xfffef9dc, 0, 0, 0x99000000, 0xd02a2321),
	wordArt("retro", "复古海报", 0xffffe8a8, 0, 0xff6b2b24, 0xffbd4f32, 0),
	wordArt("neon", "霓虹", 0xfffcddff, 0xffed72f0, 0xff6422c2, 0xb0c427e1, 0),
	wordArt("mint", "薄荷", 0xffe1fff1, 0xff86ffe1, 0, 0, 0xe0226a62),
	wordArt("ocean", "深海", 0xffe6fcff, 0xff69adff, 0xff073564, 0x8027327d, 0),
	wordArt("cream", "奶油", 0xff57352a, 0, 0, 0x60563110, 0xffffe0ac),
	wordArt("electric", "电光", 0xfff2feff, 0xffbba9ff, 0xff3c33b2, 0xb05873ff, 0),
	wordArt("red", "红印", 0xffffeee0, 0, 0, 0x50000000, 0xf0ac263a),
}

var TextTemplates = []TextPreset{
	{"headline", "主标题", "此刻开场", TextStyle{Font: BundledSans, Size: 108, Bold: true, Align: "center", Fill: 0xffffffff, Shadow: 0xc0000000, ShadowY: 5, ShadowBlur: 12}},
	{"end", "片尾", "感谢观看\nTHANKS FOR WATCHING", TextStyle{Font: BundledCondensed, Size: 68, Tracking: 3, Align: "center", Fill: 0xfff5e8ce, Background: 0xc0151519, Corner: 8, Padding: 24}},
	{"label", "地点标签", "目的地 · 城市漫步", TextStyle{Size: 49, Bold: true, Align: "left", Fill: 0xffffffff, Background: 0xf02c64ca, Corner: 12, Padding: 20}},
	{"bubble", "对白气泡", "今天去哪儿？", TextStyle{Font: BundledSans, Size: 62, Align: "center", Fill: 0xff172132, Background: 0xfff8fbff, Corner: 44, Padding: 25, Shadow: 0x66000000, ShadowY: 5, ShadowBlur: 9}},
	{"signature", "签名", "A little story", TextStyle{Font: BundledDisplay, Size: 88, Align: "center", Fill: 0xffffd6ad, Stroke: 0xa0673734, StrokeWidth: 3}},
	{"chapter", "章节", "01 / 新的旅程", TextStyle{Font: BundledCondensed, Size: 66, Bold: true, Align: "left", Underline: true, Fill: 0xffffe85e, Background: 0xc02d2549, Padding: 18}},
}

var Stickers = []Preset{
	{"star", "星形"}, {"heart", "心形"}, {"sparkle", "闪光"}, {"burst", "爆炸"},
	{"circle", "圆形"}, {"diamond", "菱形"}, {"triangle", "三角"}, {"square", "方形"},
	{"arrow", "箭头"}, {"bolt", "闪电"}, {"moon", "月亮"}, {"sun", "太阳"},
	{"cloud", "云朵"}, {"drop", "水滴"}, {"leaf", "叶子"}, {"flower", "花朵"},
	{"flag", "旗帜"}, {"check", "勾选"}, {"cross", "加号"}, {"pin", "定位"},
	{"bubble", "气泡"}, {"play", "播放"}, {"note", "音符"}, {"mountain", "山峰"},
}

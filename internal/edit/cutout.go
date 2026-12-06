package edit

var MaskKinds = []Preset{
	{"", "无"}, {"linear", "线性"}, {"mirror", "镜面"}, {"circle", "圆形"},
	{"rectangle", "圆角矩形"}, {"heart", "爱心"}, {"star", "星形"},
}

type Mask struct {
	Kind                     string
	X, Y, Width, Height      int
	Rotation, Feather, Round int
	Invert                   bool
}

func DefaultMask(kind string) Mask {
	if kind == "" {
		return Mask{}
	}
	return Mask{Kind: kind, Width: 58, Height: 64, Round: 18}
}

func (m Mask) valid() bool {
	if m.Kind == "" {
		return m == (Mask{})
	}
	return PresetIndex(MaskKinds, m.Kind) > 0 && m.X >= -100 && m.X <= 100 && m.Y >= -100 && m.Y <= 100 &&
		m.Width >= 1 && m.Width <= 200 && m.Height >= 1 && m.Height <= 200 &&
		m.Rotation >= -360 && m.Rotation <= 360 && m.Feather >= 0 && m.Feather <= 100 &&
		m.Round >= 0 && m.Round <= 100
}

type Chroma struct {
	Color                   uint32
	Strength, Smooth, Spill int
	Enabled                 bool
}

func (k Chroma) valid() bool {
	return k.Color <= 0xffffff && k.Strength >= 0 && k.Strength <= 100 &&
		k.Smooth >= 0 && k.Smooth <= 100 && k.Spill >= 0 && k.Spill <= 100
}

func (h *History) SetCutouts(id int, mask Mask, chroma Chroma) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Kind == "" {
			c.Mask, c.Chroma = mask, chroma
			if chroma.Enabled {
				c.Matte = Matte{}
			}
			p.Items[i] = c
			return h.finish(p)
		}
	}
	return false
}

func (c Item) WithMaskAt(at float64, next Mask) Item {
	previous := c.Evaluated(at).Mask
	for _, field := range []struct {
		property Property
		old, new int
	}{
		{KeyMaskX, previous.X, next.X}, {KeyMaskY, previous.Y, next.Y},
		{KeyMaskW, previous.Width, next.Width}, {KeyMaskH, previous.Height, next.Height},
		{KeyMaskRotate, previous.Rotation, next.Rotation}, {KeyMaskFeather, previous.Feather, next.Feather},
		{KeyMaskRound, previous.Round, next.Round},
	} {
		if field.old != field.new {
			c.setAnimatedValue(field.property, at, float64(field.new))
		}
	}
	return c
}

func (h *History) SetMaskAt(id int, at float64, mask Mask) bool {
	p := h.Project()
	for i, c := range p.Items {
		if c.ID == id && c.Kind == "" && c.Mask.Kind != "" {
			p.Items[i] = c.WithMaskAt(at, mask)
			return h.finish(p)
		}
	}
	return false
}

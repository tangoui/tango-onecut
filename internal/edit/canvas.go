package edit

import "strings"

type CanvasBackground struct {
	Mode  string
	Color uint32
	Blur  int
	Image string
}

const (
	BackgroundColor = "color"
	BackgroundBlur  = "blur"
	BackgroundImage = "image"
)

func (b CanvasBackground) valid() bool {
	switch b.Mode {
	case "":
		return b == (CanvasBackground{})
	case BackgroundColor:
		return b.Color <= 0xffffff && b.Blur == 0 && b.Image == ""
	case BackgroundBlur:
		return b.Blur >= 0 && b.Blur <= 100 && b.Color == 0 && b.Image == ""
	case BackgroundImage:
		return b.Image != "" && !strings.ContainsRune(b.Image, 0) && b.Color == 0 && b.Blur == 0
	}
	return false
}

func (h *History) SetBackground(id int, background CanvasBackground, all bool) bool {
	if !background.valid() {
		return false
	}
	p := h.Project()
	item, ok := p.Item(id)
	if !ok || item.Kind != "" || p.Track(item.Track).Locked {
		return false
	}
	changed := false
	for i, item := range p.Items {
		if item.Kind == "" && (all || item.ID == id) && !p.Track(item.Track).Locked && item.Background != background {
			p.Items[i].Background = background
			changed = true
		}
	}
	if changed {
		h.commit(p)
	}
	return changed
}

type Cover struct {
	Kind  string
	Frame int
	Image string
}

const (
	CoverFrame = "frame"
	CoverImage = "image"
)

func (c Cover) valid(length int) bool {
	switch c.Kind {
	case "":
		return c == (Cover{})
	case CoverFrame:
		return c.Image == "" && c.Frame >= 0 && c.Frame < length
	case CoverImage:
		return c.Frame == 0 && c.Image != "" && !strings.ContainsRune(c.Image, 0)
	}
	return false
}

func (p *Project) trimCover() {
	if p.Cover.Kind == CoverFrame {
		if p.Length() == 0 {
			p.Cover = Cover{}
		} else {
			p.Cover.Frame = min(p.Cover.Frame, p.Length()-1)
		}
	}
}

func (h *History) SetCover(cover Cover) bool {
	p := h.Project()
	if p.Cover == cover || !cover.valid(p.Length()) {
		return false
	}
	p.Cover = cover
	h.commit(p)
	return true
}

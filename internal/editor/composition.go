//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"errors"
	"image"
	"image/color"
	"math"
	"os"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/text"

	"yijian/internal/edit"
	"yijian/spike/engine"
)

type rasterKey struct {
	kind  edit.ItemKind
	label string
	color uint32
}

type sceneRenderer struct {
	w, h       int
	compositor interface {
		Compose([]engine.VideoLayer, []byte) error
		Close()
	}
	rasters map[rasterKey]*image.RGBA
	mattes  map[string]*matteCache
}

func (r *sceneRenderer) reset(w, h int) {
	if w == r.w && h == r.h {
		return
	}
	r.close()
	r.w, r.h = w, h
	r.rasters = make(map[rasterKey]*image.RGBA)
}

func (r *sceneRenderer) close() {
	for _, m := range r.mattes {
		_ = m.file.Close()
	}
	r.mattes = nil
	if r.compositor != nil {
		r.compositor.Close()
		r.compositor = nil
	}
}

type sourcePicture func(edit.Item, int) (picture, error)

type preparedScene struct {
	size   image.Point
	layers []engine.VideoLayer
	pts    int64
}

func (r *sceneRenderer) frame(project edit.Project, frame, short int, fetch sourcePicture) (picture, error) {
	scene, err := r.prepare(project, frame, short, fetch)
	if err != nil {
		return picture{}, err
	}
	image, err := scene.compose(r)
	return picture{image, scene.pts}, err
}

func (s preparedScene) compose(r *sceneRenderer) (*image.RGBA, error) {
	w, h := s.size.X, s.size.Y
	if len(s.layers) == 0 {
		if w == previewWidth && h == previewHeight {
			return blackPicture, nil
		}
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := 3; i < len(dst.Pix); i += 4 {
			dst.Pix[i] = 255
		}
		return dst, nil
	}
	if len(s.layers) == 1 {
		l := s.layers[0]
		img := l.Image
		if l.Params == (engine.LayerParams{.5, .5, 1, 1, 1, 1}) &&
			img.Rect.Size() == s.size && img.Pix[3] == 255 && img.Pix[len(img.Pix)-1] == 255 {
			return img, nil
		}
	}
	if r.compositor == nil {
		gpu, err := engine.OpenComposition(w, h)
		if err == nil {
			r.compositor = gpu
		} else {
			cpu, fallback := engine.OpenCPUComposition(w, h)
			if fallback != nil {
				return nil, errors.Join(err, fallback)
			}
			r.compositor = cpu
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := r.compositor.Compose(s.layers, dst.Pix); err != nil {
		if _, cpu := r.compositor.(*engine.CPUComposition); cpu {
			return nil, err
		}
		fallback, openErr := engine.OpenCPUComposition(w, h)
		if openErr != nil {
			return nil, errors.Join(err, openErr)
		}
		r.compositor.Close()
		r.compositor = fallback
		if fallbackErr := fallback.Compose(s.layers, dst.Pix); fallbackErr != nil {
			return nil, errors.Join(err, fallbackErr)
		}
	}
	return dst, nil
}

func (r *sceneRenderer) prepare(project edit.Project, frame, short int, fetch sourcePicture) (preparedScene, error) {
	w, h := project.Ratio.Dimensions(short)
	r.reset(w, h)
	scene := project.Scene(frame)
	var visual []edit.Layer
	var effects []edit.Layer
	for _, l := range scene {
		if l.Visible() {
			if l.Item.Kind == edit.EffectItem {
				effects = append(effects, l)
			} else {
				visual = append(visual, l)
			}
		}
	}
	if c, ok := project.CaptionAt(frame); ok {
		visual = append(visual, edit.Layer{Item: edit.Item{Kind: edit.TextItem, Text: c.Text,
			Style: edit.Style{Scale: 80, Opacity: 100, Saturation: 100, Gain: 100, Y: 37}}, Mix: 1})
	}
	result := preparedScene{size: image.Pt(w, h), pts: -1, layers: make([]engine.VideoLayer, 0, len(visual)+len(effects))}
	var transition edit.Transition
	progress := float32(0)
	if len(visual) > 1 && visual[0].Item.Track == 0 && visual[1].Item.Track == 0 {
		transition, _ = project.Transition(visual[1].Item.ID)
		progress = float32(visual[1].Mix)
	}
	for i, layer := range visual {
		c, s := layer.Item, layer.Item.Appearance()
		if i == 2 && (transition.Kind == "white" || transition.Kind == "black") {
			result.layers = append(result.layers, flashTransition(transition.Kind, progress))
		}
		if s.Opacity == 0 {
			continue
		}
		var img *image.RGBA
		if c.Kind == "" {
			shot, err := fetch(c, layer.Source)
			if err != nil {
				return preparedScene{}, err
			}
			img = shot.img
			if c.Matte.Key != "" && c.Matte.Strength > 0 {
				a, _ := project.Asset(c.Asset)
				if r.mattes == nil {
					r.mattes = make(map[string]*matteCache)
				}
				key := c.Matte.Key + ":" + a.Path
				m := r.mattes[key]
				if m == nil {
					if len(r.mattes) >= 8 {
						for _, old := range r.mattes {
							_ = old.file.Close()
						}
						clear(r.mattes)
					}
					m, err = openMatte(a.Path, c.Matte.Key)
					if err != nil {
						return preparedScene{}, err
					}
					r.mattes[key] = m
				}
				stat, err := os.Stat(a.Path)
				if err != nil || !os.SameFile(stat, m.src) || stat.Size() != m.src.Size() || !stat.ModTime().Equal(m.src.ModTime()) {
					return preparedScene{}, errors.New("源素材已变更，请重新生成遮罩")
				}
				mask, err := m.mask(shot.pts)
				if err != nil {
					return preparedScene{}, err
				}
				img = applyMatte(img, m.fit, mask, c.Matte)
			}
			if c.Track == 0 || result.pts < 0 {
				result.pts = shot.pts
			}
		} else {
			img = r.raster(c)
		}
		if img == nil {
			continue
		}
		motion := c.Motion(frame)
		scale := float64(s.Scale) / 100 * motion.Scale
		width, height := 1.0, 1.0
		if c.Kind != "" {
			width = float64(img.Rect.Dx()) / float64(w)
			height = float64(img.Rect.Dy()) / float64(h)
		} else if img.Rect.Dx()*h != img.Rect.Dy()*w {
			ratio := float64(img.Rect.Dx()*h) / float64(img.Rect.Dy()*w)
			width, height = min(1, ratio), min(1, 1/ratio)
		}
		params := engine.LayerParams{
			.5 + float32(float64(s.X)/100+motion.X), .5 + float32(float64(s.Y)/100+motion.Y), float32(scale * width), float32(scale * height),
			float32(float64(s.Opacity) / 100 * motion.Opacity), float32(s.Saturation) / 100, float32(s.Light) / 200,
		}
		applyLook(&params, c.Look, s.Filter, motion.Rotation)
		if i < 2 && transition.Frames > 0 {
			applyTransition(&params, transition.Kind, progress, i == 1)
		}
		if params[4] == 0 {
			continue
		}
		result.layers = append(result.layers, engine.VideoLayer{Image: img, Params: params})
	}
	if len(visual) == 2 && (transition.Kind == "white" || transition.Kind == "black") {
		result.layers = append(result.layers, flashTransition(transition.Kind, progress))
	}
	for _, layer := range effects {
		c := layer.Item
		if c.Look.Strength > 0 {
			result.layers = append(result.layers, effectLayer(c.Text, c.Look.Strength, frame-c.Start))
		}
	}
	return result, nil
}

func (r *sceneRenderer) raster(c edit.Item) *image.RGBA {
	key := rasterKey{c.Kind, c.Text, c.Appearance().Color}
	if im, ok := r.rasters[key]; ok {
		return im
	}
	if len(r.rasters) >= 24 {
		clear(r.rasters)
	}
	short := min(r.w, r.h)
	var img *image.RGBA
	if c.Kind == edit.TextItem {
		if c.Text == "" {
			return nil
		}
		lay := text.Shape(c.Text, text.Style{Size: float32(short) * .076, Weight: text.Bold}, text.Options{MaxWidth: float32(r.w) * .75})
		w, h := max(1, int(math.Ceil(float64(lay.Width)))+12), max(1, int(math.Ceil(float64(lay.Height)))+10)
		var list paint.List
		tint := color.NRGBA{255, 255, 255, 255}
		if key.color != 0 {
			tint = rgb(key.color)
		}
		stroke := paint.TextStroke{Width: 1, Color: color.NRGBA{A: 200}}
		list.GlyphsWithStroke(geom.Pt(6, 5), lay.Glyphs, tint, stroke)
		cpu := paint.NewCPU()
		if err := cpu.Render(&list, geom.Size{W: float32(w), H: float32(h)}, 1); err == nil {
			img = cpu.Image()
		}
	} else {
		img = sticker(c.Text, short/5, rgb(key.color))
	}
	r.rasters[key] = img
	return img
}

func rgb(value uint32) color.NRGBA {
	return color.NRGBA{uint8(value >> 16), uint8(value >> 8), uint8(value), 255}
}

func sticker(name string, size int, tint color.NRGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			a, b := 2*(float64(x)+.5)/float64(size)-1, 2*(float64(y)+.5)/float64(size)-1
			var distance float64
			if name == "heart" {
				a, b = a*1.35, -b*1.35+.1
				distance = (a*a+b*b-1)*(a*a+b*b-1)*(a*a+b*b-1) - a*a*b*b*b
			} else {
				angle := math.Mod(math.Atan2(b, a)+math.Pi/2+2*math.Pi, 2*math.Pi/5)
				angle = math.Min(angle, 2*math.Pi/5-angle)
				edge := .9 / (math.Cos(angle) + 1.6*math.Sin(angle))
				distance = math.Hypot(a, b) - edge
			}
			alpha := uint8(math.Round(255 * max(0, min(1, .5-distance*float64(size)*.5))))
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(uint16(tint.R)*uint16(alpha)/255),
				uint8(uint16(tint.G)*uint16(alpha)/255), uint8(uint16(tint.B)*uint16(alpha)/255), alpha
		}
	}
	return img
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"errors"
	"image"
	"image/color"
	"math"
	"os"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

type rasterKey struct {
	kind        edit.ItemKind
	label       string
	color       uint32
	style       edit.TextStyle
	reveal, pop float64
	source      *image.RGBA
}

type sceneRenderer struct {
	w, h       int
	compositor interface {
		Compose([]engine.VideoLayer, []byte) error
		Close()
	}
	rasters         map[rasterKey]*image.RGBA
	rasterBytes     int
	stickers        map[string]*stickerMedia
	stickerBytes    int
	mattes          map[string]*matteCache
	masks           map[int]cachedMask
	pickID          int
	pickImage       *image.RGBA
	cpuCutouts      bool
	cubes           map[string]cachedCube
	gradeTables     map[gradeTableKey]*engine.GradeTable
	backgroundPath  string
	backgroundImage *image.RGBA
}

func (r *sceneRenderer) reset(w, h int) {
	if w == r.w && h == r.h {
		return
	}
	r.close()
	r.w, r.h = w, h
	r.rasters = make(map[rasterKey]*image.RGBA)
	r.rasterBytes = 0
}

func (r *sceneRenderer) close() {
	for _, m := range r.mattes {
		_ = m.file.Close()
	}
	r.mattes = nil
	r.masks = nil
	r.stickers = nil
	r.stickerBytes = 0
	r.cubes, r.gradeTables = nil, nil
	r.backgroundPath, r.backgroundImage = "", nil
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
	return picture{img: image, pts: scene.pts}, err
}

func (r *sceneRenderer) frameAt(project edit.Project, frame, step float64, short int, fetch func(edit.Item, float64) (picture, error)) (picture, error) {
	scene, err := r.prepareAt(project, frame, step, short, fetch)
	if err != nil {
		return picture{}, err
	}
	img, err := scene.compose(r)
	return picture{img: img, pts: scene.pts}, err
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
		if l.Cutout == nil && l.Grade == nil && img != nil && l.Params == (engine.LayerParams{.5, .5, 1, 1, 1, 1}) &&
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
	return r.prepareAt(project, float64(frame), 1, short, func(item edit.Item, at float64) (picture, error) {
		return fetch(item, int(at))
	})
}

func layerSourcePosition(c edit.Item, frame, step float64) float64 {
	source := c.SourcePosition(frame - float64(c.Start) + step/2)
	if c.Frozen {
		source += .5
	}
	return source
}

func (r *sceneRenderer) prepareAt(project edit.Project, frame, step float64, short int, fetch func(edit.Item, float64) (picture, error)) (preparedScene, error) {
	return r.prepareLayers(project, project.SceneAt(frame), frame, step, short, fetch)
}

func canvasBackgroundItem(scene []edit.Layer) int {
	for _, layer := range scene {
		if layer.Visible() && layer.Item.Kind == "" && layer.Item.Appearance().Opacity > 0 && layer.Mix > 0 {
			return layer.Item.ID
		}
	}
	return 0
}

func (r *sceneRenderer) prepareLayers(project edit.Project, scene []edit.Layer, frame, step float64, short int, fetch func(edit.Item, float64) (picture, error)) (preparedScene, error) {
	r.pickImage = nil
	w, h := exportDimensions(project.Ratio, short)
	r.reset(w, h)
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
	if c, ok := project.CaptionAt(int(frame)); ok {
		cs := project.CaptionAppearance(c)
		visual = append(visual, edit.Layer{Item: edit.Item{Kind: edit.TextItem, Text: c.Text, Track: -1, Type: cs.Text,
			Style: edit.Style{Scale: 80, Opacity: 100, Saturation: 100, Gain: 100, X: cs.X, Y: cs.Y}}, Mix: 1})
	}
	if c, ok := project.LyricAt(int(frame)); ok {
		cs := project.CaptionAppearance(c)
		visual = append(visual, edit.Layer{Item: edit.Item{Kind: edit.TextItem, Text: c.Text, Track: edit.LyricsTrack, Type: cs.Text,
			Style: edit.Style{Scale: 75, Opacity: 100, Saturation: 100, Gain: 100, X: cs.X, Y: max(-100, cs.Y-14)}}, Mix: 1})
	}
	result := preparedScene{size: image.Pt(w, h), pts: -1, layers: make([]engine.VideoLayer, 0, len(visual)+len(effects))}
	backgroundID := canvasBackgroundItem(visual)
	var background []engine.VideoLayer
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
		if s.Opacity == 0 && c.ID != r.pickID {
			continue
		}
		var img *image.RGBA
		var planes *engine.VideoPlanes
		var cutout *engine.LayerCutout
		motion := c.MotionAt(frame)
		if c.Kind == "" {
			shot, err := fetch(c, layerSourcePosition(c, frame, step))
			if err != nil {
				return preparedScene{}, err
			}
			img, planes = shot.img, shot.planes
			if c.ID == r.pickID {
				r.pickImage = img
			}
			hasBackground := c.ID == backgroundID && c.Background.Mode != ""
			if img != nil && (hasBackground || s.Radius > 0) {
				img = canvasContent(img)
				shot.img = img
			}
			if hasBackground && (img != nil || planes != nil) {
				var sourceSize image.Point
				if planes != nil {
					sourceSize = planes.Size
				} else {
					sourceSize = img.Bounds().Size()
				}
				if x, y := fitCanvas(sourceSize, result.size, false); x != 1 || y != 1 {
					background, err = r.backgroundLayers(c.Background, shot, result.size)
					if err != nil {
						return preparedScene{}, err
					}
				}
			}
			var bounds image.Rectangle
			if c.Mask.Kind != "" || c.Chroma.Enabled {
				if planes != nil {
					bounds.Max = planes.Size
				} else {
					bounds = fitPixels(img)
				}
			}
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
					return preparedScene{}, apptext.Error("源素材已变更，请重新生成遮罩")
				}
				mask, err := m.mask(shot.pts)
				if err != nil {
					return preparedScene{}, err
				}
				img = applyMatte(img, m.fit, mask, c.Matte)
			}
			if c.Mask.Kind != "" || c.Chroma.Enabled {
				if r.cpuCutouts {
					img = r.cutout(c, img, bounds)
				} else {
					cutout = layerCutout(c, bounds)
				}
			}
			if c.Track == 0 || result.pts < 0 {
				result.pts = shot.pts
			}
		} else if c.Kind == edit.StickerItem && c.Asset != 0 {
			a, _ := project.Asset(c.Asset)
			var err error
			img, err = r.importedSticker(a.Path, int(frame)-c.Start)
			if err != nil {
				return preparedScene{}, err
			}
		} else {
			img = r.raster(c, motion)
		}
		if img == nil && planes == nil {
			continue
		}
		var size image.Point
		if planes != nil {
			size = planes.Size
		} else {
			size = img.Rect.Size()
		}
		scale := float64(s.Scale) / 100 * motion.Scale
		width, height := 1.0, 1.0
		if c.Kind != "" {
			width = float64(size.X) / float64(w)
			height = float64(size.Y) / float64(h)
		} else {
			fitX, fitY := fitCanvas(size, result.size, false)
			width, height = float64(fitX), float64(fitY)
		}
		params := engine.LayerParams{
			.5 + float32(float64(s.X)/100+motion.X), .5 + float32(float64(s.Y)/100+motion.Y), float32(scale * width), float32(scale * height),
			float32(float64(s.Opacity) / 100 * motion.Opacity), float32(s.Saturation) / 100, float32(s.Light) / 200,
		}
		applyLook(&params, c.Look, s.Filter, motion.Rotation)
		params[engine.LayerRadius] = float32(s.Radius) / 100
		if i < 2 && transition.Frames > 0 {
			applyTransition(&params, transition.Kind, progress, i == 1)
		}
		if params[4] == 0 {
			continue
		}
		grade, err := r.gradeTable(c.Grade)
		if err != nil {
			return preparedScene{}, err
		}
		result.layers = append(result.layers, engine.VideoLayer{Image: img, Params: params, Cutout: cutout, Planes: planes, Grade: grade})
	}
	if len(visual) == 2 && (transition.Kind == "white" || transition.Kind == "black") {
		result.layers = append(result.layers, flashTransition(transition.Kind, progress))
	}
	for _, layer := range effects {
		c := layer.Item
		if c.Look.Strength > 0 {
			result.layers = append(result.layers, effectLayer(c.Text, c.Look.Strength, int(frame)-c.Start))
		}
	}
	if len(background) > 0 {
		result.layers = append(background, result.layers...)
	}
	return result, nil
}

func (r *sceneRenderer) raster(c edit.Item, motion edit.Motion) *image.RGBA {
	key := rasterKey{kind: c.Kind, label: c.Text, color: c.Appearance().Color}
	if c.Kind == edit.TextItem {
		key.style, key.reveal, key.pop = c.Typography(), motion.Reveal, motion.Pop
	}
	if im, ok := r.rasters[key]; ok {
		return im
	}
	short := min(r.w, r.h)
	var img *image.RGBA
	if c.Kind == edit.TextItem {
		img = renderText(c.Text, key.style, short, r.w, r.h, key.reveal, key.pop)
	} else {
		img = sticker(c.Text, short/5, rgb(key.color))
	}
	if img == nil {
		return nil
	}
	r.cacheRaster(key, img)
	return img
}

func (r *sceneRenderer) cacheRaster(key rasterKey, img *image.RGBA) {
	if r.rasterBytes+len(img.Pix) > 48<<20 || len(r.rasters) >= 128 {
		clear(r.rasters)
		r.rasterBytes = 0
	}
	r.rasterBytes += len(img.Pix)
	r.rasters[key] = img
}

func rgb(value uint32) color.NRGBA {
	return color.NRGBA{uint8(value >> 16), uint8(value >> 8), uint8(value), 255}
}

func sticker(name string, size int, tint color.NRGBA) *image.RGBA {
	if name != "star" && name != "heart" {
		return vectorSticker(name, size, tint)
	}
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

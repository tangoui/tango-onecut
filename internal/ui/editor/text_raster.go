//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sync"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
	"github.com/tangoui/tango/ui/text"

	"onecut/internal/core/edit"
)

//go:embed fonts/OneCutSansSC.ttf
var sansFont []byte

//go:embed fonts/Pacifico-Regular.ttf
var pacificoFont []byte

//go:embed fonts/BebasNeue-Regular.ttf
var condensedFont []byte

var bundledFonts = []string{edit.BundledSans, edit.BundledDisplay, edit.BundledCondensed}

var registerTextFonts = sync.OnceValue(func() error {
	for i, data := range [][]byte{sansFont, pacificoFont, condensedFont} {
		if err := text.RegisterFont(bundledFonts[i], data); err != nil {
			return err
		}
	}
	return nil
})

func argb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: uint8(v >> 24)}
}

func renderText(label string, style edit.TextStyle, short, width, height int, reveal, pop float64) *image.RGBA {
	if label == "" {
		return nil
	}
	if style.Font != "" {
		_ = registerTextFonts()
	}
	unit := float32(short) / 1080
	size := float32(style.Size) * unit
	font := text.Style{Size: size, FontFamily: style.Font, Italic: style.Italic, LetterSpacing: float32(style.Tracking) * unit}
	if style.Bold {
		font.Weight = text.Bold
	}
	if style.LineSpacing != 0 {
		font.LineHeight = max(size*.8, text.LineHeightOf(font)+float32(style.LineSpacing)*unit)
	}
	layout := text.Shape(label, font, text.Options{MaxWidth: float32(width) * .75,
		MaxLines: max(1, int(float32(height)/text.LineHeightOf(font))), Ellipsis: true})
	glyphs := make([]paint.Glyph, 0, len(layout.Glyphs))
	clusters := slices.Clone(layout.GlyphCluster)
	slices.Sort(clusters)
	clusters = slices.Compact(clusters)
	visible := int(math.Ceil(reveal * float64(len(clusters))))
	offset := func(line text.Line) float32 {
		switch style.Align {
		case "center":
			return (layout.Width - line.Width) / 2
		case "right":
			return layout.Width - line.Width
		default:
			return 0
		}
	}
	lineIndex := 0
	for i, glyph := range layout.Glyphs {
		for lineIndex+1 < len(layout.Lines) && glyph.Y >= layout.Lines[lineIndex+1].Baseline-.01 {
			lineIndex++
		}
		if reveal < 1 || pop < 1 {
			index, _ := slices.BinarySearch(clusters, layout.GlyphCluster[i])
			if index >= visible {
				continue
			}
			if pop < 1 {
				phase := min(1, pop*float64(len(clusters)+2)-float64(index))
				if phase <= 0 {
					continue
				}
				glyph.Size *= float32(.65 + .35*phase + .22*math.Sin(math.Pi*phase))
				glyph.Y += size * .3 * float32(1-phase)
			}
		}
		glyph.X += offset(layout.Lines[lineIndex])
		glyphs = append(glyphs, glyph)
	}

	pad := float32(style.Padding) * unit
	// Keep the raster dimensions fixed across the reveal and pop animations.
	margin := float32(math.Ceil(float64(max(size*.35, unit*float32(style.StrokeWidth+max(absInt(style.ShadowX), absInt(style.ShadowY))+2*style.ShadowBlur)) + 2)))
	origin := geom.Pt(margin+pad, margin+pad)
	box := geom.R(margin, margin, layout.Width+2*pad, layout.Height+2*pad)
	dims := geom.Size{W: float32(math.Ceil(float64(box.Right() + margin))), H: float32(math.Ceil(float64(box.Bottom() + margin)))}
	var list paint.List
	if len(glyphs) > 0 {
		list.Fill(box, geom.Rad(float32(style.Corner)*unit), argb(style.Background))
	}
	stroke := paint.TextStroke{Color: argb(style.Stroke), Width: float32(style.StrokeWidth) * unit}
	var shadows []paint.TextShadow
	if shadow := argb(style.Shadow); shadow.A != 0 {
		shadows = []paint.TextShadow{{X: float32(style.ShadowX) * unit, Y: float32(style.ShadowY) * unit,
			Blur: float32(style.ShadowBlur) * unit, Color: shadow}}
	}
	gradient := argb(style.Gradient)
	fill := argb(style.Fill)
	glyphFill := fill
	if gradient.A != 0 {
		glyphFill = color.NRGBA{}
	}
	list.GlyphsWithEffects(origin, glyphs, glyphFill, stroke, shadows)
	underlines := func(l *paint.List, tint color.NRGBA) {
		if !style.Underline || len(glyphs) == 0 {
			return
		}
		for _, line := range layout.Lines {
			x := origin.X + offset(line)
			y := origin.Y + line.Baseline + size*.1
			l.Fill(geom.R(x, y, line.Width, max(1, size*.055)), geom.Radii{}, tint)
		}
	}
	if gradient.A == 0 {
		underlines(&list, fill)
	}
	cpu := paint.NewCPU()
	if err := cpu.Render(&list, dims, 1); err != nil {
		return nil
	}
	img := cpu.Image()
	if gradient.A == 0 {
		return img
	}
	var maskList paint.List
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	maskList.Glyphs(origin, glyphs, white)
	underlines(&maskList, white)
	mask := paint.NewCPU()
	if err := mask.Render(&maskList, dims, 1); err != nil {
		return nil
	}
	for y := range img.Rect.Dy() {
		p := min(1, max(0, (float32(y)-origin.Y)/max(1, layout.Height)))
		mix := func(a, b uint8) uint8 { return uint8(float32(a)*(1-p) + float32(b)*p + .5) }
		tint := image.NewUniform(color.NRGBA{R: mix(fill.R, gradient.R), G: mix(fill.G, gradient.G),
			B: mix(fill.B, gradient.B), A: mix(fill.A, gradient.A)})
		draw.DrawMask(img, image.Rect(0, y, img.Rect.Dx(), y+1), tint, image.Point{}, mask.Image(), image.Pt(0, y), draw.Over)
	}
	return img
}

func absInt(n int) int { return max(n, -n) }

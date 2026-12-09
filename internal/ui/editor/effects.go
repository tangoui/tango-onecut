//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"math"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type filterGrade struct {
	sat, light, warm, contrast float32
	tint                       [3]float32
}

// These grades are authored for Yijian and contain no external LUT data.
var filterGrades = map[string]filterGrade{
	"mono":   {sat: -1},
	"warm":   {warm: 1},
	"cool":   {sat: -.12, warm: -1.25, tint: [3]float32{-.018, .012, .025}},
	"sepia":  {sat: -.86, warm: 1.3, tint: [3]float32{.025, .004, -.04}},
	"vivid":  {sat: .42, contrast: .18},
	"muted":  {sat: -.37, contrast: -.13, light: .035},
	"matte":  {sat: -.24, contrast: -.38, light: .045},
	"teal":   {sat: .16, contrast: .19, tint: [3]float32{.042, .027, -.045}},
	"rose":   {sat: -.16, contrast: -.09, tint: [3]float32{.065, -.026, .028}},
	"amber":  {sat: .11, warm: 1.7, contrast: .12},
	"night":  {sat: -.32, warm: -1.2, light: -.09, contrast: .21},
	"silver": {sat: -1, contrast: .29, tint: [3]float32{-.012, .005, .017}},
}

func applyLook(p *engine.LayerParams, look edit.Look, legacy string, rotation float64) {
	grade, strength := filterGrades[look.Filter], float32(look.Strength)/100
	if look.Filter == "" && legacy != "" {
		grade, strength = filterGrades[legacy], 1
	}
	p[5] *= 1 + grade.sat*strength
	p[6] += grade.light * strength
	p[7] = grade.warm*strength + float32(look.Temperature)/65
	if look.Blend != "" {
		p[10] = float32(edit.PresetIndex(edit.BlendModes, look.Blend))
	}
	if rotation != 0 {
		sin, cos := math.Sincos(rotation * math.Pi / 180)
		p[12], p[13] = float32(cos)-1, float32(sin)
	}
	if look.FlipX {
		p[14] = 1
	}
	if look.FlipY {
		p[15] = 1
	}
	p[16], p[17] = float32(look.CropLeft)/100, float32(look.CropTop)/100
	p[18], p[19] = float32(look.CropRight)/100, float32(look.CropBottom)/100
	p[20] = float32(look.Contrast)/120 + grade.contrast*strength
	p[22], p[23] = float32(look.Shadows)/250, float32(look.Highlights)/250
	tint := float32(look.Tint) / 900
	p[24], p[25], p[26] = tint+grade.tint[0]*strength, -tint+grade.tint[1]*strength, tint+grade.tint[2]*strength
	p[27], p[28] = float32(look.Sharpen)/100, float32(look.Vignette)/100
	if p[5] != 1 || p[6] != 0 || p[7] != 0 || p[20] != 0 || p[22] != 0 || p[23] != 0 ||
		p[24] != 0 || p[25] != 0 || p[26] != 0 || p[28] != 0 {
		p[9] = 1
	}
}

func applyTransition(p *engine.LayerParams, kind string, progress float32, incoming bool) {
	weight := 1 - progress
	if incoming {
		weight = progress
	}
	switch kind {
	case "push":
		shift := -progress
		if incoming {
			shift = 1 - progress
		}
		p[0] += shift
		p[29], p[30] = 1, 1-progress
		if incoming {
			p[29], p[30] = -1, progress
		}
	case "wipe-left", "wipe-right", "wipe-up", "wipe-down":
		if incoming {
			p[29] = map[string]float32{"wipe-left": -1, "wipe-right": 1, "wipe-up": -2, "wipe-down": 2}[kind]
			p[30] = progress
		} else if progress >= 1 {
			p[4] = 0
		}
	default:
		p[4] *= weight
		p[8] = 1
		switch kind {
		case "zoom":
			zoom := 1 + .32*(1-weight)
			p[2], p[3] = p[2]*zoom, p[3]*zoom
		case "blur":
			p[11] = 14 * min(progress, 1-progress)
		}
	}
}

func effectLayer(id string, strength, frame int) engine.VideoLayer {
	kind := edit.PresetIndex(edit.Effects, id) + 1
	return engine.VideoLayer{Effect: engine.VideoEffect{Kind: engine.EffectKind(kind), Strength: float32(strength) / 100, Frame: frame}}
}

func flashTransition(kind string, progress float32) engine.VideoLayer {
	effect := engine.EffectWhite
	if kind == "black" {
		effect = engine.EffectBlack
	}
	return engine.VideoLayer{Effect: engine.VideoEffect{Kind: effect, Strength: 2 * min(progress, 1-progress)}}
}

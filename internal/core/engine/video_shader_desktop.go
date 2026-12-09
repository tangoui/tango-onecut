//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"fmt"
	"strings"
)

const videoShader = `
V2 gradeUV(V2 xy, float z, float size) {
    float row = floor(z / 8.0);
    V2 tile = V2(z - 8.0 * row, row);
    return (tile * size + xy + 0.5) / (V2(8.0, ceil(size / 8.0)) * size);
}

V3 gradeColor(TEX table, V3 rgb, float size) {
    V3 coord = clamp(rgb, 0.0, 1.0) * (size - 1.0);
    float z = floor(coord.z);
    V3 a = SAMPLE(table, gradeUV(coord.xy, z, size)).rgb;
    V3 b = SAMPLE(table, gradeUV(coord.xy, min(size - 1.0, z + 1.0), size)).rgb;
    return MIX(a, b, coord.z - z);
}

V3 composite(V3 rgb, TEX layer NV12_ARGUMENT, V2 pos, V2 size, V4 box, V4 style, V4 flags,
             V4 transform, V4 crop, V4 tone, V4 tint, V4 mask, int base CUTOUT_ARGUMENT) {
    float wipe = mask.y;
    if (wipe != 0.0) {
        float edge = abs(wipe) < 1.5 ? pos.x : pos.y;
        if (wipe < 0.0) edge = 1.0 - edge;
        if (edge >= mask.z) return rgb;
    }
    V2 local = pos - box.xy;
    if (transform.x != 0.0 || transform.y != 0.0) {
        float cs = 1.0 + transform.x;
        float aspect = size.x / size.y;
        local = V2(cs * local.x + transform.y * local.y / aspect,
                   cs * local.y - transform.y * local.x * aspect);
    }
    V2 uv = local / box.zw + V2(0.5, 0.5);
    if (uv.x < crop.x || uv.y < crop.y || uv.x >= 1.0 - crop.z || uv.y >= 1.0 - crop.w) return rgb;
    float rounded = 1.0;
    if (tone.y > 0.0) {
        V2 halfSize = (1.0 - crop.xy - crop.zw) * box.zw * size * 0.5;
        float radius = min(halfSize.x, halfSize.y) * tone.y;
        V2 localPixel = (uv - (0.5 + (crop.xy - crop.zw) * 0.5)) * box.zw * size;
        V2 q = abs(localPixel) - halfSize + radius;
        float distance = length(max(q, V2(0, 0))) + min(0.0, max(q.x, q.y)) - radius;
        rounded = clamp(0.5 - distance, 0.0, 1.0);
        if (rounded == 0.0) return rgb;
    }
    if (transform.z > 0.5) uv.x = 1.0 - uv.x;
    if (transform.w > 0.5) uv.y = 1.0 - uv.y;
    V4 rgba = layerSample(layer NV12_FORWARD, uv, base CUTOUT_FORWARD);
    if (flags.w > 0.0 || tint.w > 0.0) {
        V2 stepUV = max(1.0, flags.w) / (size * box.zw);
        V4 surround = (layerSample(layer NV12_FORWARD, uv + V2(stepUV.x, 0.0), base CUTOUT_FORWARD) +
                       layerSample(layer NV12_FORWARD, uv - V2(stepUV.x, 0.0), base CUTOUT_FORWARD) +
                       layerSample(layer NV12_FORWARD, uv + V2(0.0, stepUV.y), base CUTOUT_FORWARD) +
                       layerSample(layer NV12_FORWARD, uv - V2(0.0, stepUV.y), base CUTOUT_FORWARD)) * 0.25;
        if (flags.w > 0.0) rgba = MIX(rgba, surround, min(0.85, flags.w));
        if (tint.w > 0.0) rgba.rgb = clamp(rgba.rgb + tint.w * (rgba.rgb - surround.rgb), V3(0,0,0), V3(rgba.a,rgba.a,rgba.a));
    }
    if (flags.y > 0.5 && rgba.a > 0.0) {
        V3 straight = rgba.rgb / rgba.a;
        float luma = dot(straight, V3(0.2126, 0.7152, 0.0722));
        float shadows = 1.0 - luma;
        float lift = tone.z * shadows * shadows + tone.w * luma * luma;
        straight = MIX(V3(luma, luma, luma), straight, style.y)
                 + style.z + style.w * V3(0.07, 0.02, -0.06) + tint.rgb;
        straight = (straight - 0.5) * (1.0 + tone.x) + 0.5 + lift;
        straight *= 1.0 - mask.x * min(1.0, 2.0 * dot(uv - 0.5, uv - 0.5));
        rgba.rgb = clamp(straight, 0.0, 1.0) * rgba.a;
    }
    if (mask.w > 1.0 && rgba.a > 0.0) rgba.rgb = gradeColor(chromaTex, rgba.rgb / rgba.a, mask.w) * rgba.a;
    if (flags.z > 0.5 && rgba.a > 0.0) {
        V3 fore = rgba.rgb / rgba.a;
        V3 back = clamp(rgb, 0.0, 1.0);
        V3 blend = fore;
        if (flags.z < 1.5) blend = fore + back - fore * back;
        else if (flags.z < 2.5) blend = fore * back;
        else if (flags.z < 3.5) {
            V3 dark = 2.0 * fore * back;
            V3 light = 1.0 - 2.0 * (1.0 - fore) * (1.0 - back);
            blend = V3(back.r < 0.5 ? dark.r : light.r, back.g < 0.5 ? dark.g : light.g, back.b < 0.5 ? dark.b : light.b);
        } else if (flags.z < 4.5) blend = max(fore, back);
        else blend = min(fore, back);
        rgba.rgb = blend * rgba.a;
    }
    float opacity = style.x * rounded;
    float keep = flags.x > 0.5 ? 1.0 : 1.0 - rgba.a * opacity;
    return rgba.rgb * opacity + rgb * keep;
}
`

const videoLayerVectors = 30

type videoUniforms struct {
	viewport [4]float32
	layers   [MaxVideoLayers][videoLayerVectors][4]float32
}

func effectParameters(effect VideoEffect) [4]float32 {
	t := effect.Frame
	return [4]float32{effect.Strength, float32(t % 8192),
		float32(t%13-6) / 6, float32(t%9-4) / 4}
}

func passParameters(w, h int, pass videoPass) videoUniforms {
	u := videoUniforms{viewport: [4]float32{float32(w), float32(h)}}
	at := 0
	if pass.previous {
		copy(u.layers[0][0][:], fullFrame[:4])
		copy(u.layers[0][1][:], fullFrame[4:8])
		at++
	}
	for _, layer := range pass.layers {
		data := &u.layers[at]
		for i := range 8 {
			copy(data[i][:], layer.Params[i*4:i*4+4])
		}
		data[7][3] = 0
		if layer.Grade != nil {
			data[7][3] = float32(layer.Grade.Size)
		}
		if c := layer.Cutout; c != nil {
			data[8], data[9], data[10], data[11], data[12] = c.Bounds, c.Shape, c.Rotation, c.Key, c.Spill
			copy(data[13:29], c.Vertices[:])
			data[29][3] = 1
			if layer.Image != nil {
				data[29][0], data[29][1] = float32(layer.Image.Rect.Dx()), float32(layer.Image.Rect.Dy())
			}
		}
		if p := layer.Planes; p != nil {
			data[29][0], data[29][1], data[29][2] = float32(p.Size.X), float32(p.Size.Y), 1
			if p.FullRange {
				data[29][2] = 2
			}
		}
		at++
	}
	u.viewport[2], u.viewport[3] = float32(at), float32(pass.effect.Kind)
	if pass.effect.Kind != 0 {
		data := effectParameters(pass.effect)
		u.layers[0][0] = data
	}
	return u
}

const effectShader = `
V3 applyEffect(TEX src, V2 pos, V2 size, float kind, V4 args) {
    float strength = args.x;
    V2 pixel = floor(pos * size);
    if (kind == 2.0) {
        float block = 1.0 + floor(27.0 * strength + 0.0001);
        return SAMPLE(src, (floor(pixel / block) * block + floor(block / 2.0) + 0.5) / size).rgb;
    }
    if (kind == 6.0) {
        V2 offset = V2(args.z, args.w) * strength * 0.035;
        return SAMPLE(src, pos + offset).rgb;
    }
    V3 rgb = SAMPLE(src, pos).rgb;
    if (kind >= 11.0) {
        float step = min(size.x, size.y) * strength * 0.008;
        V2 d = kind == 11.0 ? V2(step / size.x, 0) : V2(0, step / size.y);
        V3 nearPair = SAMPLE(src, pos + d * 1.38461538).rgb + SAMPLE(src, pos - d * 1.38461538).rgb;
        V3 farPair = SAMPLE(src, pos + d * 3.23076923).rgb + SAMPLE(src, pos - d * 3.23076923).rgb;
        return rgb * 0.22702703 + nearPair * 0.31621622 + farPair * 0.07027027;
    }
    if (kind == 1.0) {
        V2 d = (1.0 + 9.0 * strength) / size;
        V3 sum = SAMPLE(src, pos + V2(d.x, 0)).rgb + SAMPLE(src, pos - V2(d.x, 0)).rgb
               + SAMPLE(src, pos + V2(0, d.y)).rgb + SAMPLE(src, pos - V2(0, d.y)).rgb
               + SAMPLE(src, pos + d).rgb + SAMPLE(src, pos - d).rgb
               + SAMPLE(src, pos + V2(d.x, -d.y)).rgb + SAMPLE(src, pos + V2(-d.x, d.y)).rgb;
        rgb = MIX(rgb, (rgb + sum) / 9.0, strength);
    } else if (kind == 3.0) {
        V2 d = pos - 0.5;
        rgb *= 1.0 - strength * min(1.0, 2.0 * dot(d, d));
    } else if (kind == 4.0) {
        float band = strength * 0.125;
        if (pos.y < band || pos.y >= 1.0 - band) rgb = V3(0,0,0);
    } else if (kind == 5.0 || kind == 9.0) {
        float flash = kind == 9.0 ? strength : strength * max(0.0, 1.0 - (args.y - floor(args.y / 15.0) * 15.0) / 4.0);
        rgb = MIX(rgb, V3(1,1,1), flash);
    } else if (kind == 7.0) {
        float dx = 9.0 * strength / size.x;
        rgb.r = SAMPLE(src, pos + V2(dx, 0)).r;
        rgb.b = SAMPLE(src, pos - V2(dx, 0)).b;
    } else if (kind == 8.0) {
        uint h = uint(pixel.x) * 67391u + uint(pixel.y) * 12289u + uint(args.y) * 52631u;
        h = (h ^ (h >> 16u)) * 73244475u;
        h ^= h >> 16u;
        float noise = (float(h & 255u) / 255.0 - 0.5) * 0.28 * strength;
        rgb += noise;
    } else if (kind == 10.0) {
        rgb *= 1.0 - strength;
    }
    return clamp(rgb, 0.0, 1.0);
}
`

func videoCalls(stride int) string {
	var source strings.Builder
	for i := range MaxVideoLayers {
		fmt.Fprintf(&source, "if (viewport.z > %d.0) rgb = composite(rgb, tex%d NV12_BIND(uv%d), pos, viewport.xy", i, i, i)
		for j := range 8 {
			fmt.Fprintf(&source, ", params[%d]", i*stride+j)
		}
		fmt.Fprintf(&source, ", %d CUTOUT_FORWARD);\n", i*stride)
	}
	return source.String()
}

func videoBody(stride int) string {
	return "if (viewport.w > 0.0) rgb = applyEffect(tex0, pos, viewport.xy, viewport.w, params[0]);\nelse {\n" + videoCalls(stride) + "}\n"
}

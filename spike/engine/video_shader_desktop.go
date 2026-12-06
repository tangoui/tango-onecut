//go:build cgo && (windows || (linux && !android))

package engine

import (
	"fmt"
	"strings"
)

const videoShader = `
void over(inout V3 rgb, TEX layer, V2 pos, V4 box, V4 style, V4 flags) {
    V2 uv = (pos - box.xy) / box.zw + V2(0.5, 0.5);
    if (uv.x < 0.0 || uv.y < 0.0 || uv.x >= 1.0 || uv.y >= 1.0) return;
    V4 rgba = SAMPLE(layer, uv);
    if (flags.y > 0.5 && rgba.a > 0.0) {
        V3 straight = rgba.rgb / rgba.a;
        float luma = dot(straight, V3(0.2126, 0.7152, 0.0722));
        straight = MIX(V3(luma, luma, luma), straight, style.y)
                 + style.z + style.w * V3(0.07, 0.02, -0.06);
        rgba.rgb = clamp(straight, 0.0, 1.0) * rgba.a;
    }
    float keep = flags.x > 0.5 ? 1.0 : 1.0 - rgba.a * style.x;
    rgb = rgba.rgb * style.x + rgb * keep;
}
`

type videoUniforms struct {
	viewport [4]float32
	layers   [MaxVideoLayers]LayerParams
}

func videoParameters(w, h int, layers []VideoLayer) videoUniforms {
	u := videoUniforms{viewport: [4]float32{float32(w), float32(h), float32(len(layers))}}
	for i, layer := range layers {
		u.layers[i] = layer.Params
	}
	return u
}

func videoCalls() string {
	var source strings.Builder
	for i := range MaxVideoLayers {
		fmt.Fprintf(&source, "if (viewport.z > %d.0) over(rgb, tex%d, pos, params[%d], params[%d], params[%d]);\n",
			i, i, i*3, i*3+1, i*3+2)
	}
	return source.String()
}

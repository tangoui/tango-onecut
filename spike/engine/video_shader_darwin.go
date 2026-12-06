//go:build darwin && cgo

package engine

import (
	"fmt"
	"strings"
)

func metalComputeShader(cutouts bool) string {
	var src strings.Builder
	src.WriteString(`#include <metal_stdlib>
using namespace metal;
#define V2 float2
#define V3 float3
#define V4 float4
#define TEX texture2d<float>
#define MIX mix
#define CUTOUT_ARGUMENT , constant float4 *params
#define CUTOUT_FORWARD , params
#define LOOP
#define NV12_ARGUMENT , TEX chromaTex
#define NV12_FORWARD , chromaTex
#define NV12_BIND(tex) , tex
float4 readLinear(texture2d<float> tex, float2 uv) {
    constexpr sampler linearSampler(coord::normalized, address::clamp_to_edge, filter::linear);
    return tex.sample(linearSampler, uv);
}
#define SAMPLE(src, uv) readLinear(src, uv)
`)
	stride := 8
	if cutouts {
		stride = videoLayerVectors
		src.WriteString(cutoutShader)
	} else {
		src.WriteString(`V4 layerSample(TEX layer NV12_ARGUMENT, V2 uv, int base CUTOUT_ARGUMENT) { return SAMPLE(layer, uv); }`)
	}
	src.WriteString(videoShader)
	src.WriteString(effectShader)
	src.WriteString("kernel void compose(")
	for i := range MaxVideoLayers {
		fmt.Fprintf(&src, "texture2d<float> tex%d [[texture(%d)]], ", i, i)
		fmt.Fprintf(&src, "texture2d<float> uv%d [[texture(%d)]], ", i, MaxVideoLayers+1+i)
	}
	fmt.Fprintf(&src, `texture2d<float, access::write> dest [[texture(%d)]],
    constant float4 *params [[buffer(0)]], constant float4 &viewport [[buffer(1)]],
    uint2 pixel [[thread_position_in_grid]]) {
    uint2 size = uint2(dest.get_width(), dest.get_height());
    if (any(pixel >= size)) return;
    float2 pos = (float2(pixel) + 0.5) / viewport.xy;
    float3 rgb = 0;
`, MaxVideoLayers)
	src.WriteString(videoBody(stride))
	src.WriteString("dest.write(float4(rgb, 1), pixel); }")
	return src.String()
}

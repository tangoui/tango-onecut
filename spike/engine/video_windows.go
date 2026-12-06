//go:build windows && cgo

package engine

/*
#include <stdlib.h>
#include "video_windows.h"
*/
import "C"

import (
	"fmt"
	"image"
	"strings"
	"unsafe"

	"github.com/tangoui/tango/ui/paint"
)

const windowCompositionName = "Direct3D 11"

const d3dVertex = `
float4 main(uint id : SV_VertexID) : SV_Position {
    float2 p = float2((id << 1) & 2, id & 2);
    return float4(p * float2(2.0, -2.0) + float2(-1.0, 1.0), 0.0, 1.0);
}
`

func d3dPixel() string {
	var src strings.Builder
	src.WriteString(`
#define V2 float2
#define V3 float3
#define V4 float4
#define TEX Texture2D
#define SAMPLE(src, uv) src.SampleLevel(filterLinear, uv, 0)
#define MIX lerp
cbuffer Video : register(b0) { float4 viewport; float4 params[64]; };
SamplerState filterLinear : register(s0);
`)
	for i := range MaxVideoLayers {
		fmt.Fprintf(&src, "Texture2D tex%d : register(t%d);\n", i, i)
	}
	src.WriteString(videoShader)
	src.WriteString(effectShader)
	src.WriteString("float4 main(float4 pixel : SV_Position) : SV_Target { float2 pos = pixel.xy / viewport.xy; float3 rgb = 0;\n")
	src.WriteString(videoBody())
	src.WriteString("return float4(rgb, 1.0); }")
	return src.String()
}

type d3dVideo struct {
	ptr  *C.WindowVideo
	last [MaxVideoLayers]*image.RGBA
}

func openWindowComposition(ctx paint.WindowVideoContext) (windowComposition, error) {
	if ctx.Backend != paint.WindowVideoD3D11 || ctx.D3D11Device == 0 || ctx.D3D11Context == 0 {
		return nil, fmt.Errorf("D3D11 window video context unavailable")
	}
	vs, ps := C.CString(d3dVertex), C.CString(d3dPixel())
	defer C.free(unsafe.Pointer(vs))
	defer C.free(unsafe.Pointer(ps))
	var log [2048]C.char
	ptr := C.window_video_open(C.uintptr_t(ctx.D3D11Device), C.uintptr_t(ctx.D3D11Context),
		vs, ps, &log[0], C.int(len(log)))
	if ptr == nil {
		return nil, fmt.Errorf("D3D11 video shader: %s", C.GoString(&log[0]))
	}
	return &d3dVideo{ptr: ptr}, nil
}

func (v *d3dVideo) Close() { C.window_video_close(v.ptr) }

func (v *d3dVideo) draw(target paint.WindowVideoTarget, layers []VideoLayer) error {
	passes, err := videoPasses(layers)
	if err != nil {
		return err
	}
	w, h := C.uint(target.Size.X), C.uint(target.Size.Y)
	if len(passes) > 1 {
		if hr := C.window_video_scratch(v.ptr, w, h); hr < 0 {
			return fmt.Errorf("D3D11 video scratch: HRESULT 0x%08x", uint32(hr))
		}
	}
	for i, pass := range passes {
		input, output := -1, -1
		if pass.previous {
			input = (i - 1) % 2
		}
		if i < len(passes)-1 {
			output = i % 2
		}
		if err := v.upload(pass); err != nil {
			return err
		}
		u := passParameters(target.Size.X, target.Size.Y, pass)
		C.window_video_draw(v.ptr, C.uintptr_t(target.D3D11RTV), w, h,
			(*C.float)(unsafe.Pointer(&u)), C.int(input), C.int(output))
	}
	return nil
}

func (v *d3dVideo) upload(pass videoPass) error {
	offset := 0
	if pass.previous {
		offset = 1
	}
	for j, layer := range pass.layers {
		i := j + offset
		img := layer.Image
		if v.last[i] == img {
			continue
		}
		hr := C.window_video_upload(v.ptr, C.uint(i), C.uint(img.Rect.Dx()), C.uint(img.Rect.Dy()),
			unsafe.Pointer(&img.Pix[0]), C.uint(img.Stride))
		if hr < 0 {
			return fmt.Errorf("D3D11 video upload: HRESULT 0x%08x", uint32(hr))
		}
		v.last[i] = img
	}
	clear(v.last[len(pass.layers)+offset:])
	return nil
}

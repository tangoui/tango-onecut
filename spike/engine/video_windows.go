//go:build windows && cgo

package engine

/*
#include <stdlib.h>
#include "video_windows.h"
*/
import "C"

import (
	"fmt"
	"strings"
	"time"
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
	fmt.Fprintf(&src, `
#define V2 float2
#define V3 float3
#define V4 float4
#define TEX Texture2D
#define SAMPLE(src, uv) src.SampleLevel(filterLinear, uv, 0)
#define MIX lerp
#define CUTOUT_ARGUMENT
#define CUTOUT_FORWARD
#define LOOP [loop]
#define VIDEO_NV12
#define VIDEO_PREPASS
#define NV12_ARGUMENT , TEX chromaTex
#define NV12_FORWARD , chromaTex
#define NV12_BIND(tex) , tex
cbuffer Video : register(b0) { float4 viewport; float4 params[%d]; };
SamplerState filterLinear : register(s0);
`, MaxVideoLayers*videoLayerVectors)
	for i := range MaxVideoLayers {
		fmt.Fprintf(&src, "Texture2D tex%d : register(t%d);\n", i, i)
		fmt.Fprintf(&src, "Texture2D uv%d : register(t%d);\n", i, i+MaxVideoLayers)
	}
	src.WriteString(cutoutShader)
	src.WriteString(videoShader)
	src.WriteString(effectShader)
	src.WriteString("float4 main(float4 pixel : SV_Position) : SV_Target { if (viewport.w < 0.0) return cutoutPixel(tex0, uv0, floor(pixel.xy), viewport.xy, 0); float2 pos = pixel.xy / viewport.xy; float3 rgb = 0;\n")
	src.WriteString(videoBody(videoLayerVectors))
	src.WriteString("return float4(rgb, 1.0); }")
	return src.String()
}

type d3dVideo struct {
	ptr    *C.WindowVideo
	last   [MaxVideoLayers]videoUpload
	grades [MaxVideoLayers]*GradeTable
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
		var prepared C.uint
		for j, layer := range pass.layers {
			if layer.Cutout == nil && layer.Planes == nil {
				continue
			}
			slot := j
			if pass.previous {
				slot++
			}
			size := layer.size()
			w, h := C.uint(size.X), C.uint(size.Y)
			rtv := C.window_video_prepared_target(v.ptr, C.uint(slot), w, h)
			if rtv == 0 {
				return fmt.Errorf("D3D11 video preprocessing target unavailable")
			}
			u := passParameters(size.X, size.Y, videoPass{layers: []VideoLayer{layer}})
			u.viewport[3] = -1
			v.render(rtv, w, h, &u, -1, -1, C.int(slot), 0)
			prepared |= 1 << slot
		}
		u := passParameters(target.Size.X, target.Size.Y, pass)
		v.render(C.uintptr_t(target.D3D11RTV), w, h, &u, C.int(input), C.int(output), -1, prepared)
	}
	return nil
}

func (v *d3dVideo) render(rtv C.uintptr_t, w, h C.uint, u *videoUniforms, input, output, prep C.int, prepared C.uint) {
	gpu := C.window_video_draw(v.ptr, rtv, w, h, (*C.float)(unsafe.Pointer(u)),
		input, output, prep, prepared, flag(PreviewTiming))
	if gpu >= 0 {
		PreviewDuration("gpu", time.Duration(float64(gpu)*float64(time.Second)))
	}
}

func (v *d3dVideo) upload(pass videoPass) error {
	defer PreviewTimer("upload")()
	offset := 0
	if pass.previous {
		offset = 1
	}
	for j, layer := range pass.layers {
		i := j + offset
		if layer.Grade != nil && v.grades[i] != layer.Grade {
			im := layer.Grade.Pixels
			hr := C.window_video_upload(v.ptr, C.uint(i+2*MaxVideoLayers), C.uint(im.Rect.Dx()), C.uint(im.Rect.Dy()),
				unsafe.Pointer(&im.Pix[0]), C.uint(im.Stride), 4)
			if hr < 0 {
				return fmt.Errorf("D3D11 grading table upload: HRESULT 0x%08x", uint32(hr))
			}
			v.grades[i] = layer.Grade
		}
		upload := videoUpload{layer.Image, layer.Planes}
		if v.last[i] == upload {
			continue
		}
		for j, plane := range upload.textures() {
			hr := C.window_video_upload(v.ptr, C.uint(i+j*MaxVideoLayers), C.uint(plane.size.X), C.uint(plane.size.Y),
				unsafe.Pointer(&plane.pixels[0]), C.uint(plane.stride), C.uint(plane.channels))
			if hr < 0 {
				return fmt.Errorf("D3D11 video upload: HRESULT 0x%08x", uint32(hr))
			}
		}
		v.last[i] = upload
	}
	clear(v.last[len(pass.layers)+offset:])
	return nil
}

//go:build darwin && cgo

package engine

/*
#include "native.h"
#include <stdlib.h>
*/
import "C"

import (
	"image"
	"runtime"
	"time"
	"unsafe"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/apptext"
)

const UsesMetalComposition = true

type Composition struct {
	ptr           *C.Composition
	cutouts       *C.Composition
	width, height int
	grades        [2][MaxVideoLayers]*GradeTable
}

type PreviewSurface struct {
	handle uintptr
	w, h   int
}

func (s *PreviewSurface) Size() image.Point { return image.Pt(s.w, s.h) }

type WindowPreview struct{}

func NewWindowPreview(func(string)) *WindowPreview { return nil }
func (*WindowPreview) Planar() bool                { return false }

func (*WindowPreview) Surface(image.Point, []VideoLayer, func() *image.RGBA) *PreviewSurface {
	return nil
}

func NewPreviewSurface(img *image.RGBA) *PreviewSurface {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	handle := uintptr(C.surface_from_rgba(bytePointer(img.Pix), C.int(w), C.int(h)))
	if handle == 0 {
		return nil
	}
	s := &PreviewSurface{handle, w, h}
	runtime.AddCleanup(s, func(h uintptr) { C.surface_release(C.uintptr_t(h)) }, handle)
	return s
}

func (s *PreviewSurface) Texture(r geom.Rect, seq uint64) paint.ExternalTexture {
	return paint.ExternalTexture{Handle: s.handle, W: s.w, H: s.h, Rect: r, Gen: seq,
		Lease: &paint.ExternalTextureLease{Acquire: func() func() {
			handle := C.uintptr_t(s.handle)
			C.surface_retain(handle)
			runtime.KeepAlive(s)
			return func() { C.surface_release(handle) }
		}},
	}
}

var (
	metalSource  = metalComputeShader(false)
	metalCutouts = metalComputeShader(true)
)

func openMetalComposition(width, height int, shader string) (*C.Composition, error) {
	source := C.CString(shader)
	defer C.free(unsafe.Pointer(source))
	p := C.composition_open(C.int(width), C.int(height), source)
	if p == nil {
		return nil, apptext.Error("无法初始化 Metal 合成")
	}
	return p, nil
}

func OpenComposition(width, height int) (*Composition, error) {
	p, err := openMetalComposition(width, height, metalSource)
	if err != nil {
		return nil, err
	}
	return &Composition{ptr: p, width: width, height: height}, nil
}

func (p *Composition) Close() {
	C.composition_close(p.ptr)
	C.composition_close(p.cutouts)
}

func (p *Composition) Compose(layers []VideoLayer, dst []byte) error {
	if len(dst) != p.width*p.height*4 {
		return apptext.Error("无效的合成输出")
	}
	passes, err := videoPasses(layers)
	if err != nil {
		return err
	}
	compositor := p.ptr
	gradeSlots := &p.grades[0]
	for _, layer := range layers {
		if layer.Cutout != nil {
			if p.cutouts == nil {
				p.cutouts, err = openMetalComposition(p.width, p.height, metalCutouts)
				if err != nil {
					return err
				}
			}
			compositor = p.cutouts
			gradeSlots = &p.grades[1]
			break
		}
	}
	for i, pass := range passes {
		stopUpload := PreviewTimer("upload")
		var previous C.int
		if pass.previous {
			previous = 1
		}
		for j, l := range pass.layers {
			slot := j + int(previous)
			if err := uploadMetalLayer(compositor, slot, l.Image, l.Params); err != nil {
				return err
			}
			if l.Grade != nil && gradeSlots[slot] != l.Grade {
				table := l.Grade.Pixels
				if C.composition_grade(compositor, C.int(slot), bytePointer(table.Pix), C.int(table.Rect.Dx()), C.int(table.Rect.Dy())) != 0 {
					return apptext.Error("Metal 无法上传调色表")
				}
				gradeSlots[slot] = l.Grade
			}
		}
		stopUpload()
		var out *C.uint8_t
		if i == len(passes)-1 {
			out = bytePointer(dst)
		}
		view, packed := metalPassParameters(p.width, p.height, pass)
		parameters := unsafe.Pointer(&packed[0][0])
		paramBytes := unsafe.Sizeof(packed)
		if compositor == p.cutouts {
			u := passParameters(p.width, p.height, pass)
			parameters = unsafe.Pointer(&u.layers[0][0][0])
			paramBytes = unsafe.Sizeof(u.layers)
		}
		var gpu C.double
		var timing *C.double
		if PreviewTiming {
			timing = &gpu
		}
		if C.composition_render_pass(compositor, (*C.float)(unsafe.Pointer(&view[0])), previous,
			(*C.float)(parameters), C.size_t(paramBytes), out, timing) != 0 {
			return apptext.Error("Metal 无法完成合成")
		}
		if gpu > 0 {
			PreviewDuration("gpu", time.Duration(float64(gpu)*float64(time.Second)))
		}
	}
	return nil
}

func metalPassParameters(w, h int, pass videoPass) ([4]float32, [MaxVideoLayers]LayerParams) {
	var packed [MaxVideoLayers]LayerParams
	n := 0
	if pass.previous {
		packed[0] = fullFrame
		n++
	}
	for _, layer := range pass.layers {
		packed[n] = layer.Params
		packed[n][31] = 0
		if layer.Grade != nil {
			packed[n][31] = float32(layer.Grade.Size)
		}
		n++
	}
	if pass.effect.Kind != 0 {
		effect := effectParameters(pass.effect)
		copy(packed[0][:4], effect[:])
	}
	return [4]float32{float32(w), float32(h), float32(n), float32(pass.effect.Kind)}, packed
}

func (p *Composition) Layer(index int, img *image.RGBA, params LayerParams) error {
	return uploadMetalLayer(p.ptr, index, img, params)
}

func uploadMetalLayer(compositor *C.Composition, index int, img *image.RGBA, params LayerParams) error {
	if img.Stride != img.Rect.Dx()*4 || C.composition_layer(compositor, C.int(index), bytePointer(img.Pix),
		C.int(img.Rect.Dx()), C.int(img.Rect.Dy()), (*C.float)(unsafe.Pointer(&params[0]))) != 0 {
		return apptext.Error("无法上传合成图层")
	}
	return nil
}

func (p *Composition) Render(layers int, dst []byte) error {
	if len(dst) != p.width*p.height*4 || C.composition_render(p.ptr, C.int(layers), bytePointer(dst)) != 0 {
		return apptext.Error("Metal 无法完成合成")
	}
	return nil
}

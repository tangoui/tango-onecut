//go:build darwin && cgo

package engine

/*
#include "native.h"
*/
import "C"

import (
	"errors"
	"image"
	"runtime"
	"unsafe"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
)

type Composition struct {
	ptr           *C.Composition
	width, height int
}

type PreviewSurface struct {
	handle uintptr
	w, h   int
}

func (s *PreviewSurface) Size() image.Point { return image.Pt(s.w, s.h) }

type WindowPreview struct{}

func NewWindowPreview(func(string)) *WindowPreview { return nil }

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

func OpenComposition(width, height int) (*Composition, error) {
	p := C.composition_open(C.int(width), C.int(height))
	if p == nil {
		return nil, errors.New("无法初始化 Metal 合成")
	}
	return &Composition{p, width, height}, nil
}

func (p *Composition) Close() { C.composition_close(p.ptr) }

// Params contain the normalized position, size, color and opacity of a premultiplied RGBA layer.
type LayerParams [12]float32

func (p *Composition) Layer(index int, img *image.RGBA, params LayerParams) error {
	if img.Stride != img.Rect.Dx()*4 || C.composition_layer(p.ptr, C.int(index), bytePointer(img.Pix),
		C.int(img.Rect.Dx()), C.int(img.Rect.Dy()), (*C.float)(unsafe.Pointer(&params[0]))) != 0 {
		return errors.New("无法上传合成图层")
	}
	return nil
}

func (p *Composition) Render(layers int, dst []byte) error {
	if len(dst) != p.width*p.height*4 || C.composition_render(p.ptr, C.int(layers), bytePointer(dst)) != 0 {
		return errors.New("Metal 无法完成合成")
	}
	return nil
}

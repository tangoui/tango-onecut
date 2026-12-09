//go:build darwin && cgo

package engine

/*
#cgo LDFLAGS: -framework Vision -framework CoreVideo
#include "native.h"
*/
import "C"

import (
	"image"

	"onecut/internal/core/apptext"
)

type PersonMatte struct{ ptr *C.PersonMatte }

func OpenPersonMatte() (*PersonMatte, error) {
	p := C.person_matte_open()
	if p == nil {
		return nil, apptext.Error("此系统没有可用的 Vision 人像分割")
	}
	return &PersonMatte{p}, nil
}

func (m *PersonMatte) Close() { C.person_matte_close(m.ptr) }

func (m *PersonMatte) Mask(img *image.RGBA, dst []byte, w, h int) error {
	if img.Stride != img.Rect.Dx()*4 || w <= 0 || h <= 0 || len(dst) != w*h {
		return apptext.Error("遮罩尺寸无效")
	}
	if rc := C.person_matte_frame(m.ptr, bytePointer(img.Pix), C.int(img.Rect.Dx()), C.int(img.Rect.Dy()), bytePointer(dst), C.int(w), C.int(h)); rc != 0 {
		return apptext.Errorf("Vision 人像分割失败 (%d)", rc)
	}
	return nil
}

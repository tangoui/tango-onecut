//go:build darwin && cgo

package engine

/*
#cgo LDFLAGS: -framework Foundation -framework IOSurface -framework Metal -framework AudioToolbox
#include "native.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"

	"unsafe"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/apptext"
)

type mixer struct{ ptr *C.Mixer }

func openMixer() (*mixer, error) {
	mask := titleMask()
	ptr := C.mixer_open(bytePointer(mask.Pix), C.int(mask.Rect.Dx()), C.int(mask.Rect.Dy()))
	if ptr == nil {
		return nil, errors.New("create Metal compositor and IOSurface")
	}
	return &mixer{ptr: ptr}, nil
}

func (m *mixer) close() { C.mixer_close(m.ptr) }

func (m *mixer) render(a, b []byte, blend float32, flash bool) error {
	if C.mixer_render(m.ptr, bytePointer(a), bytePointer(b), C.float(blend), flag(flash)) != 0 {
		return errors.New("run Metal compositor")
	}
	return nil
}

func (m *mixer) read(dst []byte) error {
	checkFrame(dst)
	if C.mixer_read(m.ptr, bytePointer(dst)) != 0 {
		return errors.New("read composed IOSurface")
	}
	return nil
}

func (m *mixer) texture(bounds geom.Rect, generation uint64) paint.ExternalTexture {
	surface := C.mixer_surface(m.ptr)
	return paint.ExternalTexture{
		Handle: uintptr(surface), W: Width, H: Height, Rect: bounds, Gen: generation,
		Lease: &paint.ExternalTextureLease{Acquire: func() func() {
			C.surface_retain(surface)
			return func() { C.surface_release(surface) }
		}},
	}
}

type Playback struct{ ptr *C.Playback }

func StartPlayback(pcmPath string, ranges []int64) (*Playback, error) {
	if len(ranges) < 2 || len(ranges)%2 != 0 {
		return nil, errors.New("empty playback range")
	}
	spans := make([]PlaybackSpan, 0, len(ranges)/2)
	for i := 0; i < len(ranges); i += 2 {
		spans = append(spans, PlaybackSpan{Path: pcmPath, Start: ranges[i], Count: ranges[i+1]})
	}
	return StartPlaybackSpans(spans)
}

func StartPlaybackSpans(spans []PlaybackSpan) (*Playback, error) {
	if len(spans) == 0 {
		return nil, errors.New("empty playback range")
	}
	indices := make(map[string]int64)
	var paths []*C.char
	ranges := make([]int64, 0, 3*len(spans))
	for _, span := range spans {
		if span.Start < 0 || span.Count <= 0 {
			return nil, errors.New("invalid playback range")
		}
		n := int64(-1)
		if span.Path != "" {
			var exists bool
			n, exists = indices[span.Path]
			if !exists {
				n = int64(len(paths))
				indices[span.Path] = n
				path := C.CString(span.Path)
				defer C.free(unsafe.Pointer(path))
				paths = append(paths, path)
			}
		}
		ranges = append(ranges, span.Start, span.Count, n)
	}
	var code C.int
	ptr := C.playback_open((**C.char)(unsafe.Pointer(unsafe.SliceData(paths))), C.int(len(paths)), (*C.int64_t)(unsafe.Pointer(&ranges[0])), C.int(len(spans)), &code)
	if ptr == nil {
		return nil, apptext.Errorf("Core Audio 无法开始播放（%d）", code)
	}
	return &Playback{ptr}, nil
}

func (p *Playback) Position() int64 { return int64(C.playback_position(p.ptr)) }
func (p *Playback) Close()          { C.playback_close(p.ptr) }

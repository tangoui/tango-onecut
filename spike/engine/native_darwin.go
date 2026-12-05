//go:build darwin && cgo

package engine

/*
#cgo pkg-config: libavformat libavcodec libswscale libavutil
#cgo LDFLAGS: -framework Foundation -framework IOSurface -framework Metal
#include "native.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"unsafe"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
)

const (
	Width      = C.WIDTH
	Height     = C.HEIGHT
	FPS        = C.FPS
	SampleRate = C.RATE
	FrameBytes = Width * Height * 4
)

func status(code C.int) error {
	if code >= 0 {
		return nil
	}
	if code == C.media_eof() {
		return io.EOF
	}
	var message [256]C.char
	C.media_error(code, &message[0], C.size_t(len(message)))
	return errors.New(C.GoString(&message[0]))
}

type Reader struct{ ptr *C.Reader }

func OpenReader(path string) (*Reader, error) {
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.reader_open(s, &code)
	if ptr == nil {
		return nil, fmt.Errorf("open video %s: %w", path, status(code))
	}
	return &Reader{ptr: ptr}, nil
}

func (r *Reader) Close() { C.reader_close(r.ptr) }

func (r *Reader) Next(dst []byte) (int64, error) {
	checkFrame(dst)
	var pts C.int64_t
	err := status(C.reader_next(r.ptr, bytePointer(dst), &pts))
	return int64(pts), err
}

// At returns the presentation frame covering the requested source time.
// Callers use seek for a discontinuity and can reuse the decode cursor during playback.
func (r *Reader) At(us int64, seek bool, dst []byte) (int64, error) {
	checkFrame(dst)
	var pts C.int64_t
	code := C.reader_at(r.ptr, C.int64_t(us), flag(seek), bytePointer(dst), &pts)
	return int64(pts), status(code)
}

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

type Exporter struct{ ptr *C.Exporter }

func OpenExporter(path string) (*Exporter, error) {
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.export_open(s, &code)
	if ptr == nil {
		return nil, fmt.Errorf("open export %s: %w", path, status(code))
	}
	return &Exporter{ptr: ptr}, nil
}

func (e *Exporter) Close() { C.export_close(e.ptr) }

func (e *Exporter) Video(bgra []byte) error {
	checkFrame(bgra)
	return status(C.export_video(e.ptr, bytePointer(bgra)))
}

func (e *Exporter) AudioSize() int { return int(C.export_audio_size(e.ptr)) }

func (e *Exporter) Audio(pcm []int16) error {
	if len(pcm) == 0 || len(pcm) > e.AudioSize() {
		return errors.New("invalid AAC input block size")
	}
	return status(C.export_audio(e.ptr, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm))))
}

func (e *Exporter) Finish() error { return status(C.export_finish(e.ptr)) }

func checkFrame(frame []byte) {
	if len(frame) != FrameBytes {
		panic("expected a packed 1080p BGRA frame")
	}
}

func bytePointer(data []byte) *C.uint8_t {
	return (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(data)))
}

func flag(value bool) C.int {
	if value {
		return 1
	}
	return 0
}

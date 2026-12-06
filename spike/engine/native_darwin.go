//go:build darwin && cgo

package engine

/*
#cgo pkg-config: libavformat libavcodec libswscale libswresample libavutil
#cgo LDFLAGS: -framework Foundation -framework IOSurface -framework Metal -framework AudioToolbox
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

type Reader struct {
	ptr   *C.Reader
	bytes int
}

func OpenReader(path string) (*Reader, error) {
	return OpenReaderSize(path, Width, Height)
}

func OpenReaderSize(path string, width, height int) (*Reader, error) {
	if width < 2 || height < 2 || width > Width || height > Width || width%2 != 0 || height%2 != 0 {
		return nil, errors.New("invalid decode size")
	}
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.reader_open_size(s, C.int(width), C.int(height), &code)
	if ptr == nil {
		return nil, fmt.Errorf("open video %s: %w", path, status(code))
	}
	return &Reader{ptr: ptr, bytes: width * height * 4}, nil
}

func (r *Reader) Close() { C.reader_close(r.ptr) }

type Info struct {
	DurationUS, StartUS int64
	Width, Height       int
	HasAudio            bool
}

func (r *Reader) Info() (Info, error) {
	var duration, start C.int64_t
	var width, height, audio C.int
	err := status(C.reader_info(r.ptr, &duration, &start, &width, &height, &audio))
	return Info{int64(duration), int64(start), int(width), int(height), audio != 0}, err
}

func (r *Reader) Next(dst []byte) (int64, error) {
	if len(dst) != r.bytes {
		return 0, errors.New("invalid decode buffer")
	}
	var pts C.int64_t
	err := status(C.reader_next(r.ptr, bytePointer(dst), &pts))
	return int64(pts), err
}

// At returns the presentation frame covering the requested source time.
// Callers use seek for a discontinuity and can reuse the decode cursor during playback.
func (r *Reader) At(us int64, seek bool, dst []byte) (int64, error) {
	if len(dst) != r.bytes {
		return 0, errors.New("invalid decode buffer")
	}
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

type Exporter struct {
	ptr   *C.Exporter
	bytes int
}

func OpenExporter(path string) (*Exporter, error) {
	return openExporter(path, Width, Height, false)
}

func OpenRGBAExporter(path string, width, height int) (*Exporter, error) {
	return openExporter(path, width, height, true)
}

func openExporter(path string, width, height int, rgba bool) (*Exporter, error) {
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.export_open_size(s, C.int(width), C.int(height), flag(rgba), &code)
	if ptr == nil {
		return nil, fmt.Errorf("open export %s: %w", path, status(code))
	}
	return &Exporter{ptr: ptr, bytes: width * height * 4}, nil
}

func (e *Exporter) Close() { C.export_close(e.ptr) }

func (e *Exporter) Video(bgra []byte) error {
	if len(bgra) != e.bytes {
		return errors.New("invalid encoder frame size")
	}
	return status(C.export_video(e.ptr, bytePointer(bgra)))
}

func (e *Exporter) AudioSize() int { return int(C.export_audio_size(e.ptr)) }

func (e *Exporter) Audio(pcm []int16) error {
	if len(pcm) == 0 || len(pcm) > e.AudioSize() {
		return errors.New("invalid AAC input block size")
	}
	return status(C.export_audio(e.ptr, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm))))
}

func (e *Exporter) AudioStereo(pcm []int16) error {
	if len(pcm) < 2 || len(pcm)%2 != 0 || len(pcm)/2 > e.AudioSize() {
		return errors.New("invalid stereo AAC input block size")
	}
	return status(C.export_audio_stereo(e.ptr, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/2)))
}

type AudioReader struct{ ptr *C.AudioReader }

func OpenAudio(path string) (*AudioReader, error) {
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.audio_open(s, &code)
	if ptr == nil {
		return nil, fmt.Errorf("open audio: %w", status(code))
	}
	return &AudioReader{ptr}, nil
}

func (a *AudioReader) Next(originUS int64, pcm []int16) (offset int64, frames int, err error) {
	var index C.int64_t
	n := C.audio_next(a.ptr, C.int64_t(originUS), &index, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/2))
	return int64(index), max(0, int(n)), status(n)
}

func (a *AudioReader) Close() { C.audio_close(a.ptr) }

func (a *AudioReader) Info() (start, duration int64, err error) {
	var begin, length C.int64_t
	err = status(C.audio_info(a.ptr, &begin, &length))
	return int64(begin), int64(length), err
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

type PlaybackSpan struct {
	Path         string
	Start, Count int64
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
		return nil, fmt.Errorf("Core Audio 无法开始播放（%d）", code)
	}
	return &Playback{ptr}, nil
}

func (p *Playback) Position() int64 { return int64(C.playback_position(p.ptr)) }
func (p *Playback) Close()          { C.playback_close(p.ptr) }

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

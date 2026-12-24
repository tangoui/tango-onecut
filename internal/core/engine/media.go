//go:build cgo && (darwin || windows || (linux && !android))

package engine

/*
#cgo pkg-config: libavformat libavcodec libswscale libswresample libavutil
#include "native.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"io"
	"sync"
	"unsafe"
)

const (
	Width      = C.WIDTH
	Height     = C.HEIGHT
	FPS        = C.FPS
	SampleRate = C.RATE
	FrameBytes = Width * Height * 4
)

// TargetUS is inside the frame rather than on a rounded microsecond boundary.
func TargetUS(frame int) int64 { return (int64(frame)*1_000_000 + 500_000) / FPS }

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
	ptr     *C.Reader
	bytes   int
	size    image.Point
	content image.Point
}

func OpenReader(path string) (*Reader, error) {
	return OpenReaderSize(path, Width, Height)
}

func OpenReaderSize(path string, width, height int) (*Reader, error) {
	if width < 2 || height < 2 || width > 4096 || height > 4096 || width%2 != 0 || height%2 != 0 {
		return nil, errors.New("invalid decode size")
	}
	s := C.CString(path)
	defer C.free(unsafe.Pointer(s))
	var code C.int
	ptr := C.reader_open_size(s, C.int(width), C.int(height), &code)
	if ptr == nil {
		return nil, fmt.Errorf("open video %s: %w", path, status(code))
	}
	var contentWidth, contentHeight C.int
	C.reader_content_size(ptr, &contentWidth, &contentHeight)
	return &Reader{ptr: ptr, bytes: width * height * 4, size: image.Pt(width, height),
		content: image.Pt(int(contentWidth), int(contentHeight))}, nil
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
	return r.at(us, seek, false, false, dst)
}

// AtRGBA decodes the same frame as At in RGBA byte order.
func (r *Reader) AtRGBA(us int64, seek bool, dst []byte) (int64, error) {
	return r.at(us, seek, true, false, dst)
}

// ContentSize is the size of the fitted picture before transparent canvas padding.
func (r *Reader) ContentSize() image.Point { return r.content }

func (r *Reader) AtContentRGBA(us int64, seek bool, dst []byte) (int64, error) {
	return r.at(us, seek, true, true, dst)
}

func (r *Reader) at(us int64, seek, rgba, content bool, dst []byte) (int64, error) {
	size := r.size
	if content {
		size = r.content
	}
	if len(dst) != size.X*size.Y*4 {
		return 0, errors.New("invalid decode buffer")
	}
	var pts C.int64_t
	code := C.reader_at(r.ptr, C.int64_t(us), flag(seek), flag(rgba), flag(content), bytePointer(dst), &pts)
	return int64(pts), status(code)
}

type VideoPlanes struct {
	Size      image.Point
	FullRange bool
	Pixels    []byte
}

// AtNV12 returns nil planes when the decoded frame requires the RGBA path.
// The decode cursor still covers us in that case.
func (r *Reader) AtNV12(us int64, seek bool) (*VideoPlanes, int64, error) {
	pixels := make([]byte, r.bytes/8*3)
	var pts C.int64_t
	code := C.reader_at_nv12(r.ptr, C.int64_t(us), flag(seek), bytePointer(pixels), &pts)
	if C.reader_nv12_unsupported(code) != 0 {
		return nil, 0, nil
	}
	if err := status(code); err != nil {
		return nil, 0, err
	}
	return &VideoPlanes{Size: r.size, FullRange: code != 0, Pixels: pixels}, int64(pts), nil
}

func (p *VideoPlanes) RGBA() (*image.RGBA, error) {
	w, h := p.Size.X, p.Size.Y
	if w < 2 || h < 2 || w > 4096 || h > 4096 || w%2 != 0 || h%2 != 0 || len(p.Pixels) != w*h*3/2 {
		return nil, errors.New("invalid NV12 frame")
	}
	img := image.NewRGBA(image.Rectangle{Max: p.Size})
	// libswscale SIMD may read past the last sample on a short row.
	data := make([]byte, len(p.Pixels)+64)
	copy(data, p.Pixels)
	if err := status(C.nv12_rgba(bytePointer(data), bytePointer(img.Pix), C.int(w), C.int(h), flag(p.FullRange))); err != nil {
		return nil, err
	}
	return img, nil
}

type PlaybackSpan struct {
	Path         string
	Start, Count int64
}

type Exporter struct {
	ptr   *C.Exporter
	bytes int
}

type ExportSettings struct {
	Width, Height, FPS int
	Bitrate            int64
	HEVC               bool
	Muxer              string
}

func (s ExportSettings) native(muxer *C.char, rgba bool) C.ExportOptions {
	return C.ExportOptions{width: C.int(s.Width), height: C.int(s.Height), fps: C.int(s.FPS),
		rgba: flag(rgba), bitrate: C.int64_t(s.Bitrate), hevc: flag(s.HEVC), muxer: muxer}
}

// encoderLifecycle serializes hardware encoder startup and teardown. Some
// Windows drivers crash when a codec probe overlaps an export being opened.
var encoderLifecycle sync.Mutex

func ProbeVideoEncoder(s ExportSettings) (string, error) {
	muxer := C.CString(s.Muxer)
	defer C.free(unsafe.Pointer(muxer))
	opts := s.native(muxer, true)
	var code C.int
	encoderLifecycle.Lock()
	defer encoderLifecycle.Unlock()
	name := C.export_probe_video(&opts, &code)
	return C.GoString(name), status(code)
}

func OpenConfiguredExporter(path string, s ExportSettings) (*Exporter, error) {
	return OpenExporterWithCover(path, s, nil, image.Point{})
}

func OpenExporterWithCover(path string, s ExportSettings, jpeg []byte, size image.Point) (*Exporter, error) {
	muxer, output := C.CString(s.Muxer), C.CString(path)
	defer C.free(unsafe.Pointer(muxer))
	defer C.free(unsafe.Pointer(output))
	opts := s.native(muxer, true)
	var code C.int
	encoderLifecycle.Lock()
	defer encoderLifecycle.Unlock()
	ptr := C.export_open_cover(output, &opts, bytePointer(jpeg), C.int(len(jpeg)), C.int(size.X), C.int(size.Y), &code)
	if ptr == nil {
		return nil, fmt.Errorf("open export %s: %w", path, status(code))
	}
	return &Exporter{ptr: ptr, bytes: s.Width * s.Height * 4}, nil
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
	encoderLifecycle.Lock()
	defer encoderLifecycle.Unlock()
	ptr := C.export_open_size(s, C.int(width), C.int(height), flag(rgba), &code)
	if ptr == nil {
		return nil, fmt.Errorf("open export %s: %w", path, status(code))
	}
	return &Exporter{ptr: ptr, bytes: width * height * 4}, nil
}

func (e *Exporter) Close() {
	encoderLifecycle.Lock()
	defer encoderLifecycle.Unlock()
	C.export_close(e.ptr)
}

func (e *Exporter) Encoder() string { return C.GoString(C.export_encoder(e.ptr)) }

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

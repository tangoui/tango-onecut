//go:build darwin && cgo

package engine

import (
	"fmt"
	"image"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	PreviewFrames = 180
	ExportFrames  = 270
)

var FlashFrames = [...]int{30, 143, 245}

type clip struct {
	reader       *Reader
	pixels       []byte
	last, source int
}

// Timeline is a fixed test scene. It owns one synchronous compositor output.
// The caller must finish sampling a texture before asking for the next frame.
type Timeline struct {
	mix       *mixer
	clips     []clip
	preview   bool
	renderGen uint64
}

func openTimeline(paths []string, source []int, preview bool) (*Timeline, error) {
	mix, err := openMixer()
	if err != nil {
		return nil, err
	}
	t := &Timeline{mix: mix, preview: preview}
	for i, path := range paths {
		reader, err := OpenReader(path)
		if err != nil {
			t.Close()
			return nil, err
		}
		t.clips = append(t.clips, clip{reader, make([]byte, FrameBytes), -2, source[i]})
	}
	return t, nil
}

func OpenPreview(a, b string) (*Timeline, error) {
	return openTimeline([]string{a, b}, []int{14, 90}, true)
}

func OpenEdit(a, b string) (*Timeline, error) {
	return openTimeline([]string{a, b, a}, []int{14, 70, 207}, false)
}

func (t *Timeline) Close() {
	for _, input := range t.clips {
		input.reader.Close()
	}
	t.mix.close()
}

func titleMask() *image.Alpha {
	tt, err := opentype.Parse(goregular.TTF)
	if err != nil {
		panic(err)
	}
	face, err := opentype.NewFace(tt, &opentype.FaceOptions{Size: 48, DPI: 72})
	if err != nil {
		panic(err)
	}
	defer face.Close()
	dst := image.NewAlpha(image.Rect(0, 0, 640, 80))
	d := font.Drawer{Dst: dst, Src: image.White, Face: face, Dot: fixed.P(0, 56)}
	d.DrawString("Timeline preview / export")
	return dst
}

// TargetUS is inside the frame rather than on a rounded microsecond boundary.
func TargetUS(frame int) int64 { return (int64(frame)*1_000_000 + 500_000) / FPS }

func (c *clip) at(frame int) ([]byte, error) {
	frame += c.source
	if frame == c.last {
		return c.pixels, nil
	}
	// A missed display deadline can skip several frames. Decoding forward
	// from the current position is cheaper than restarting the entire GOP.
	seek := c.last < 0 || frame < c.last || frame-c.last > 12
	pts, err := c.reader.At(TargetUS(frame), seek, c.pixels)
	if err != nil {
		return nil, err
	}
	if pts != (int64(frame)*1_000_000+FPS/2)/FPS {
		return nil, fmt.Errorf("source frame %d has unexpected PTS %d us", frame, pts)
	}
	c.last = frame
	return c.pixels, nil
}

func (t *Timeline) Render(frame int) error {
	limit := ExportFrames
	if t.preview {
		limit = PreviewFrames
	}
	if frame < 0 || frame >= limit {
		return fmt.Errorf("timeline frame out of range: %d", frame)
	}
	first, second, firstFrame, secondFrame := 0, -1, frame, 0
	var blend float32
	switch {
	case t.preview:
		second, secondFrame = 1, frame
		blend = float32(frame+1) / (PreviewFrames + 1)
	case frame >= 198:
		first, firstFrame = 2, frame-198
	case frame >= 108:
		first, firstFrame = 1, frame-78
	case frame >= 78:
		second, secondFrame = 1, frame-78
		blend = float32(secondFrame+1) / 31
	}
	a, err := t.clips[first].at(firstFrame)
	if err != nil {
		return err
	}
	var b []byte
	if second >= 0 {
		b, err = t.clips[second].at(secondFrame)
		if err != nil {
			return err
		}
	}
	flash := false
	for _, cue := range FlashFrames {
		flash = flash || (frame >= cue && frame < cue+3)
	}
	if err := t.mix.render(a, b, blend, flash); err != nil {
		return err
	}
	t.renderGen++
	return nil
}

func (t *Timeline) Read(dst []byte) error { return t.mix.read(dst) }

func (t *Timeline) Texture(bounds geom.Rect) paint.ExternalTexture {
	return t.mix.texture(bounds, t.renderGen)
}

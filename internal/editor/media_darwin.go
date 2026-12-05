//go:build darwin && cgo

package editor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"yijian/internal/edit"
	"yijian/spike/engine"
)

const (
	previewWidth  = 640
	previewHeight = 360
	previewBytes  = previewWidth * previewHeight * 4
	frameSamples  = engine.SampleRate / edit.FPS
	maxPCM        = 640 << 20
)

func Probe(path string) (engine.Info, int, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov":
	default:
		return engine.Info{}, 0, errors.New("请选择 SDR MP4 或 MOV 文件")
	}
	reader, err := engine.OpenReaderSize(path, previewWidth, previewHeight)
	if err != nil {
		return engine.Info{}, 0, err
	}
	defer reader.Close()
	info, err := reader.Info()
	if err != nil {
		return engine.Info{}, 0, fmt.Errorf("读取 SDR 视频信息: %w", err)
	}
	if !info.HasAudio {
		return engine.Info{}, 0, errors.New("此版本需要带声音的视频")
	}
	frames := int((info.DurationUS*edit.FPS + 999_999) / 1_000_000)
	return info, frames, nil
}

func sourceTime(p edit.Project, frame int, info engine.Info) (int64, error) {
	n, ok := p.SourceFrame(frame)
	if !ok {
		return 0, errors.New("播放头超出时间线")
	}
	// Sample the middle of each output interval. The last partial interval
	// is clipped to the source duration.
	return min(engine.TargetUS(n), info.DurationUS-1), nil
}

type renderSource struct {
	reader *engine.Reader
	info   engine.Info
	last   int64
}

func newRenderSource(path string, width, height int) (*renderSource, error) {
	reader, err := engine.OpenReaderSize(path, width, height)
	if err != nil {
		return nil, err
	}
	info, err := reader.Info()
	if err != nil {
		reader.Close()
		return nil, err
	}
	return &renderSource{reader: reader, info: info, last: -1}, nil
}

func (v *renderSource) read(target int64, dst []byte) (int64, error) {
	seek := v.last < 0 || target < v.last || target-v.last > 140_000
	pts, err := v.reader.At(target, seek, dst)
	if err == nil {
		v.last = target
	}
	return pts, err
}

func frameImage(bgra []byte) *image.RGBA {
	img := &image.RGBA{Pix: bgra, Stride: previewWidth * 4, Rect: image.Rect(0, 0, previewWidth, previewHeight)}
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+2] = bgra[i+2], bgra[i]
	}
	return img
}

func audioFile(ctx context.Context, path string, origin int64, frames int, dir string) (string, error) {
	size := int64(frames) * frameSamples * 4
	if size > maxPCM {
		return "", errors.New("素材超过本版本的原声缓存容量（约 58 分钟）")
	}
	audio, err := engine.OpenAudio(path)
	if err != nil {
		return "", err
	}
	defer audio.Close()
	f, err := os.CreateTemp(dir, ".audio-*.pcm")
	if err != nil {
		return "", err
	}
	defer f.Close()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(f.Name())
		}
	}()
	if err := f.Truncate(size); err != nil {
		return "", err
	}
	pcm := make([]int16, 2*65536)
	raw := make([]byte, len(pcm)*2)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		at, n, err := audio.Next(origin, pcm)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		first := max(int64(0), at)
		last := min(int64(frames)*frameSamples, at+int64(n))
		if first >= last {
			continue
		}
		out := raw[:(last-first)*4]
		if _, err := binary.Encode(out, binary.LittleEndian, pcm[(first-at)*2:(last-at)*2]); err != nil {
			return "", err
		}
		if _, err := f.WriteAt(out, first*4); err != nil {
			return "", err
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ok = true
	return f.Name(), nil
}

// The ranges are source sample offsets and lengths on the same project
// grid as the video. AudioQueue and the AAC muxer both consume this mapping.
func audioRanges(p edit.Project, from int) []int64 {
	var out []int64
	for _, c := range p.Clips {
		length := c.Out - c.In
		if from >= length {
			from -= length
			continue
		}
		out = append(out, int64(c.In+from)*frameSamples, int64(length-from)*frameSamples)
		from = 0
	}
	return out
}

type audioCursor struct {
	f      *os.File
	ranges []int64
	used   int64
}

func (r *audioCursor) take(raw []byte) error {
	for len(raw) > 0 && len(r.ranges) > 0 {
		n := min(len(raw)/4, int(r.ranges[1]-r.used))
		_, err := r.f.ReadAt(raw[:n*4], (r.ranges[0]+r.used)*4)
		if err != nil {
			return err
		}
		raw = raw[n*4:]
		r.used += int64(n)
		if r.used == r.ranges[1] {
			r.ranges = r.ranges[2:]
			r.used = 0
		}
	}
	if len(raw) > 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func Export(ctx context.Context, p edit.Project, path string, progress func(float64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".mp4") {
		return errors.New("请选择 .mp4 输出文件")
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("输出已存在: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := p.CheckSource(); err != nil {
		return err
	}
	total := p.Length()
	if total == 0 {
		return errors.New("时间线上没有可导出的片段")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".yijian-export-*.mp4")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err := f.Close(); err != nil {
		return err
	}

	v, err := newRenderSource(p.Source, engine.Width, engine.Height)
	if err != nil {
		return err
	}
	defer v.reader.Close()
	pcmPath, err := audioFile(ctx, p.Source, v.info.StartUS, p.SourceFrames, "")
	if err != nil {
		return err
	}
	defer os.Remove(pcmPath)
	pcm, err := os.Open(pcmPath)
	if err != nil {
		return err
	}
	defer pcm.Close()
	if err := encode(ctx, p, v, &audioCursor{f: pcm, ranges: audioRanges(p, 0)}, temp, progress); err != nil {
		return err
	}
	ready, err := os.OpenFile(temp, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(ready.Sync(), ready.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The destination may have appeared since Lstat. Link is atomic and
	// refuses to replace any existing directory entry.
	return os.Link(temp, path)
}

func encode(ctx context.Context, p edit.Project, v *renderSource, audio *audioCursor, path string, progress func(float64)) error {
	exporter, err := engine.OpenExporter(path)
	if err != nil {
		return err
	}
	defer exporter.Close()
	block := exporter.AudioSize()
	raw, pcm := make([]byte, 4*block), make([]int16, 2*block)
	pixels := make([]byte, engine.FrameBytes)
	total := p.Length()
	totalSamples, wrote := total*frameSamples, 0
	for frame := range total {
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := sourceTime(p, frame, v.info)
		if err != nil {
			return err
		}
		if _, err := v.read(target, pixels); err != nil {
			return err
		}
		if err := exporter.Video(pixels); err != nil {
			return err
		}
		for wrote < (frame+1)*frameSamples {
			n := min(block, totalSamples-wrote)
			if err := audio.take(raw[:n*4]); err != nil {
				return err
			}
			if _, err := binary.Decode(raw[:n*4], binary.LittleEndian, pcm[:n*2]); err != nil {
				return err
			}
			if err := exporter.AudioStereo(pcm[:n*2]); err != nil {
				return err
			}
			wrote += n
		}
		if progress != nil {
			progress(float64(frame+1) / float64(total) * 0.99)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return exporter.Finish()
}

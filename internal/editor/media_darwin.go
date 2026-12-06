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
	return sourcePTS(n, info), nil
}

func sourcePTS(frame int, info engine.Info) int64 {
	return min(engine.TargetUS(frame), info.DurationUS-1)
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
	return frameImageSized(bgra, previewWidth, previewHeight)
}

func frameImageSized(bgra []byte, width, height int) *image.RGBA {
	img := &image.RGBA{Pix: bgra, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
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
	files map[string]*os.File
	spans []engine.PlaybackSpan
	used  int64
}

func (r *audioCursor) take(raw []byte) error {
	for len(raw) > 0 && len(r.spans) > 0 {
		span := r.spans[0]
		n := min(len(raw)/4, int(span.Count-r.used))
		if span.Path == "" {
			clear(raw[:n*4])
		} else {
			if _, err := r.files[span.Path].ReadAt(raw[:n*4], (span.Start+r.used)*4); err != nil {
				return err
			}
		}
		raw = raw[n*4:]
		r.used += int64(n)
		if r.used == span.Count {
			r.spans = r.spans[1:]
			r.used = 0
		}
	}
	if len(raw) > 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

var ErrSecondary = errors.New("副轨含有片段。将它们移到主轨或移除后再导出")

func playbackSpans(p edit.Project, from int, sources map[int]string) []engine.PlaybackSpan {
	var spans []engine.PlaybackSpan
	at := from
	for _, c := range p.Items {
		if c.Track != 0 {
			break
		}
		if c.End() <= at {
			continue
		}
		if c.Start > at {
			spans = append(spans, engine.PlaybackSpan{Count: int64(c.Start-at) * frameSamples})
			at = c.Start
		}
		span := engine.PlaybackSpan{Count: int64(c.End()-at) * frameSamples}
		if !c.Frozen {
			span.Path = sources[c.Asset]
			span.Start = int64(c.In+at-c.Start) * frameSamples
		}
		spans = append(spans, span)
		at = c.End()
	}
	if at < p.Length() {
		spans = append(spans, engine.PlaybackSpan{Count: int64(p.Length()-at) * frameSamples})
	}
	return spans
}

func usedAudio(p edit.Project) map[int]bool {
	used := make(map[int]bool)
	for _, c := range p.Items {
		if c.Track == 0 && !c.Frozen {
			used[c.Asset] = true
		}
	}
	return used
}

func prepareAudio(ctx context.Context, p edit.Project, dir string) (map[int]string, error) {
	paths := make(map[int]string)
	used, remaining := usedAudio(p), int64(maxPCM)
	for _, asset := range p.Assets {
		if !used[asset.ID] {
			continue
		}
		need := int64(asset.Frames) * frameSamples * 4
		if need > remaining {
			removeAudio(paths)
			return nil, errors.New("草稿原声缓存超过 640 MiB")
		}
		info, _, err := Probe(asset.Path)
		if err == nil {
			paths[asset.ID], err = audioFile(ctx, asset.Path, info.StartUS, asset.Frames, dir)
		}
		if err != nil {
			removeAudio(paths)
			return nil, err
		}
		remaining -= need
	}
	return paths, nil
}

func removeAudio(paths map[int]string) {
	for _, path := range paths {
		if path != "" {
			_ = os.Remove(path)
		}
	}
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
	if p.HasSecondary() {
		return ErrSecondary
	}
	for _, c := range p.Items {
		a, _ := p.Asset(c.Asset)
		if err := a.Check(); err != nil {
			return err
		}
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

	paths, err := prepareAudio(ctx, p, "")
	if err != nil {
		return err
	}
	defer removeAudio(paths)
	files := make(map[string]*os.File)
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	for _, name := range paths {
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		files[name] = file
	}
	if err := encode(ctx, p, &audioCursor{files: files, spans: playbackSpans(p, 0, paths)}, temp, progress); err != nil {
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

func encode(ctx context.Context, p edit.Project, audio *audioCursor, path string, progress func(float64)) error {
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
	var source *renderSource
	sourceID, lastFrame := 0, -1
	defer func() {
		if source != nil {
			source.reader.Close()
		}
	}()
	for frame := range total {
		if err := ctx.Err(); err != nil {
			return err
		}
		c, n, ok := p.Sample(frame)
		if !ok {
			clear(pixels)
			lastFrame = -1
		} else {
			if c.Asset != sourceID {
				if source != nil {
					source.reader.Close()
				}
				a, _ := p.Asset(c.Asset)
				source, err = newRenderSource(a.Path, engine.Width, engine.Height)
				if err != nil {
					return err
				}
				sourceID, lastFrame = c.Asset, -1
			}
			if lastFrame != n {
				if _, err := source.read(sourcePTS(n, source.info), pixels); err != nil {
					return err
				}
				lastFrame = n
			}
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

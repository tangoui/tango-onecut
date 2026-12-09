//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"errors"

	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

const (
	previewWidth  = 640
	previewHeight = 360
	previewBytes  = previewWidth * previewHeight * 4
	frameSamples  = engine.SampleRate / edit.FPS
	maxPCM        = 640 << 20
)

func Probe(path string) (engine.Info, int, error) {
	info, frames, err := probeVideo(path)
	if err == nil && !info.HasAudio {
		return engine.Info{}, 0, apptext.Error("请选择带声音的视频")
	}
	return info, frames, err
}

func probeVideo(path string) (engine.Info, int, error) {
	if err := checkImportFile(path); err != nil {
		return engine.Info{}, 0, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov":
	default:
		return engine.Info{}, 0, apptext.Error("不支持的文件格式，请选择 SDR MP4 或 MOV")
	}
	reader, err := engine.OpenReaderSize(path, previewWidth, previewHeight)
	if err != nil {
		return engine.Info{}, 0, err
	}
	defer reader.Close()
	info, err := reader.Info()
	if err != nil {
		return engine.Info{}, 0, apptext.Errorf("读取 SDR 视频信息: %w", err)
	}
	frames := int((info.DurationUS*edit.FPS + 999_999) / 1_000_000)
	return info, frames, nil
}

func checkImportFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return apptext.Errorf("无法读取「%s」: %w", filepath.Base(path), err)
	}
	if info.IsDir() {
		return apptext.Errorf("「%s」是文件夹，请打开文件夹并选择文件", filepath.Base(path))
	}
	if !info.Mode().IsRegular() {
		return apptext.Errorf("「%s」不是普通文件", filepath.Base(path))
	}
	return nil
}

func sourceTime(p edit.Project, frame int, info engine.Info) (int64, error) {
	n, ok := p.SourceFrame(frame)
	if !ok {
		return 0, apptext.Error("播放头超出时间线")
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
	return v.readPixels(target, dst, v.reader.At)
}

func (v *renderSource) readPixels(target int64, dst []byte, decode func(int64, bool, []byte) (int64, error)) (int64, error) {
	seek := v.needsSeek(target)
	defer decodeTimer(seek)()
	pts, err := decode(target, seek, dst)
	if err == nil {
		v.last = target
	}
	return pts, err
}

func decodeTimer(seek bool) func() {
	stage := "decode"
	if seek {
		stage = "decode_seek"
	}
	return engine.PreviewTimer(stage)
}

func (v *renderSource) needsSeek(target int64) bool {
	return v.last < 0 || target < v.last || target-v.last > 140_000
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
		return "", apptext.Error("素材超过本版本的原声缓存容量（约 58 分钟）")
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
		if p.ItemAudible(c) {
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
			return nil, apptext.Error("草稿原声缓存超过 640 MiB")
		}
		origin, err := audioOrigin(asset)
		if err == nil {
			paths[asset.ID], err = audioFile(ctx, asset.Path, origin, asset.Frames, dir)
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
	return exportScene(ctx, p, path, 1080, progress, nil)
}

func exportScene(ctx context.Context, p edit.Project, path string, short int, progress func(float64), observe func(int, *image.RGBA)) error {
	options := defaultExportOptions()
	options.Short = short
	return exportWithOptions(ctx, p, path, options, progress, observe)
}

func exportWithOptions(ctx context.Context, p edit.Project, path string, options exportOptions, progress func(float64), observe func(int, *image.RGBA)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	settings, err := options.settings(p.Ratio)
	if err != nil {
		return err
	}
	extension := "." + string(options.Format)
	if !strings.EqualFold(filepath.Ext(path), extension) {
		return apptext.Errorf("请选择 %s 输出文件", extension)
	}
	if _, err := os.Lstat(path); err == nil {
		return apptext.Errorf("输出已存在: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var coverPath, tempJPEG string
	var cover []byte
	var coverSize image.Point
	if options.Format == exportMP4 && p.Cover.Kind != "" {
		coverPath = strings.TrimSuffix(path, filepath.Ext(path)) + ".jpg"
		if _, err := os.Lstat(coverPath); err == nil {
			return apptext.Errorf("封面输出已存在: %w", os.ErrExist)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		cover, coverSize, err = renderCover(ctx, p, options)
		if err != nil {
			return err
		}
		tempJPEG, err = stageCover(coverPath, cover)
		if err != nil {
			return err
		}
		defer os.Remove(tempJPEG)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".onecut-export-*"+extension)
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if options.Format == exportSRT {
		if len(p.Captions) == 0 {
			_ = f.Close()
			return apptext.Error("没有可导出的字幕")
		}
		_, writeErr := f.Write(srt(p.Captions))
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return err
		}
	} else {
		if err := f.Close(); err != nil {
			return err
		}
		if err := exportMedia(ctx, p, temp, options, settings, cover, coverSize, progress, observe); err != nil {
			return err
		}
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
	return publishCover(temp, path, tempJPEG, coverPath)
}

func exportMedia(ctx context.Context, p edit.Project, temp string, options exportOptions, settings engine.ExportSettings, cover []byte, coverSize image.Point, progress func(float64), observe func(int, *image.RGBA)) error {
	if p.Length() == 0 {
		return apptext.Error("时间线上没有可导出的片段")
	}
	for _, c := range p.Items {
		if c.Asset != 0 && (p.ItemAudible(c) || options.video() && p.ItemVisible(c)) {
			a, _ := p.Asset(c.Asset)
			if err := a.Check(); err != nil {
				return err
			}
		}
	}
	exporter, err := engine.OpenExporterWithCover(temp, settings, cover, coverSize)
	if err != nil {
		return videoEncoderError(options.HEVC && options.video(), err)
	}
	defer exporter.Close()
	paths, err := prepareAudio(ctx, p, "")
	if err != nil {
		return err
	}
	defer removeAudio(paths)
	audio, err := newSampleMixer(ctx, p, paths, 0)
	if err != nil {
		return err
	}
	defer audio.close()
	if !options.BurnCaptions {
		p.Captions, p.Lyrics = nil, nil
	}
	return encodeMedia(ctx, p, options, audio, exporter, progress, observe)
}

func encodeMedia(ctx context.Context, p edit.Project, options exportOptions, audio *sampleMixer, exporter *engine.Exporter, progress func(float64), observe func(int, *image.RGBA)) error {
	block := exporter.AudioSize()
	pcm := make([]int16, 2*block)
	total := p.Length()
	totalSamples, wrote := int64(total)*frameSamples, int64(0)
	writeAudio := func(until int64) error {
		for wrote < until {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := int(min(int64(block), totalSamples-wrote))
			if err := audio.take(pcm[:n*2]); err != nil {
				return err
			}
			if err := exporter.AudioStereo(pcm[:n*2]); err != nil {
				return err
			}
			wrote += int64(n)
			if !options.video() && progress != nil {
				progress(float64(wrote) / float64(totalSamples) * 0.99)
			}
		}
		return nil
	}
	if !options.video() {
		if err := writeAudio(totalSamples); err != nil {
			return err
		}
		return exporter.Finish()
	}
	pool := previewPool{readers: make(map[int]*Preview), renderer: sceneRenderer{cpuCutouts: !engine.UsesMetalComposition}}
	defer func() {
		for _, r := range pool.readers {
			r.source.reader.Close()
		}
		pool.renderer.close()
	}()
	fps := options.FPS
	frames := (total*fps + edit.FPS - 1) / edit.FPS
	step := float64(edit.FPS) / float64(fps)
	for frame := range frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		pic, err := pool.frameAt(p, float64(frame*edit.FPS)/float64(fps), step, options.shortSide())
		if err != nil {
			return err
		}
		if observe != nil {
			observe(frame, pic.img)
		}
		if err := exporter.Video(pic.img.Pix); err != nil {
			return err
		}
		if err := writeAudio(min(totalSamples, int64(frame+1)*engine.SampleRate/int64(fps))); err != nil {
			return err
		}
		if progress != nil {
			progress(float64(frame+1) / float64(frames) * 0.99)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return exporter.Finish()
}

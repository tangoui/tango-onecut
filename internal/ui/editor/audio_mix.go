//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

func probeMusic(path string) (edit.Asset, error) {
	if err := checkImportFile(path); err != nil {
		return edit.Asset{}, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".mp3", ".m4a", ".aac":
	default:
		return edit.Asset{}, apptext.Error("不支持的文件格式，请选择 WAV、MP3、M4A 或 AAC")
	}
	a, err := engine.OpenAudio(path)
	if err != nil {
		return edit.Asset{}, err
	}
	defer a.Close()
	_, us, err := a.Info()
	abs, pathErr := filepath.Abs(path)
	return edit.Asset{Path: abs, Frames: int((us*edit.FPS + 999999) / 1000000), Audio: true}, errors.Join(err, pathErr)
}

func audioOrigin(a edit.Asset) (int64, error) {
	if !a.Audio {
		info, _, err := Probe(a.Path)
		return info.StartUS, err
	}
	r, err := engine.OpenAudio(a.Path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	start, _, err := r.Info()
	return start, err
}

type sampleMixer struct {
	project   edit.Project
	files     map[int]*os.File
	denoised  map[int]*os.File
	stretched map[int]*os.File
	sample    int
	scratch   []byte
	mixed     []float64
}

func newSampleMixer(ctx context.Context, project edit.Project, paths map[int]string, from int) (*sampleMixer, error) {
	m := &sampleMixer{project: project, files: make(map[int]*os.File), sample: from * frameSamples,
		scratch: make([]byte, frameSamples*4), mixed: make([]float64, frameSamples*2)}
	for id, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			m.close()
			return nil, err
		}
		m.files[id] = f
	}
	processed := make(map[[2]int]*os.File)
	m.denoised = make(map[int]*os.File)
	for _, item := range project.Items {
		if item.End() <= from || item.Denoise == 0 || !project.ItemAudible(item) {
			continue
		}
		key := [2]int{item.Asset, item.Denoise}
		f := processed[key]
		if f == nil {
			asset, _ := project.Asset(item.Asset)
			path, err := denoiseCache(ctx, asset, paths[item.Asset], item.Denoise)
			if err == nil {
				f, err = os.Open(path)
			}
			if err != nil {
				m.close()
				return nil, err
			}
			processed[key] = f
		}
		m.denoised[item.ID] = f
	}
	if err := m.stretch(ctx, from); err != nil {
		m.close()
		return nil, err
	}
	return m, nil
}

func (m *sampleMixer) close() {
	for _, f := range m.files {
		_ = f.Close()
	}
	seen := make(map[*os.File]bool)
	for _, f := range m.denoised {
		if !seen[f] {
			_ = f.Close()
			seen[f] = true
		}
	}
	for _, f := range m.stretched {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}
}

func (m *sampleMixer) source(c edit.Item) *os.File {
	if f := m.denoised[c.ID]; f != nil {
		return f
	}
	return m.files[c.Asset]
}

func (m *sampleMixer) take(dst []int16) error {
	for len(dst) > 0 {
		frame, offset := m.sample/frameSamples, m.sample%frameSamples
		count := min(len(dst)/2, frameSamples-offset)
		mix, raw := m.mixed[:count*2], m.scratch[:count*4]
		clear(mix)
		layers := m.project.Scene(frame)
		edge := edit.Transition{}
		var right edit.Item
		if len(layers) >= 2 && layers[0].Item.Track == 0 && layers[1].Item.Track == 0 {
			right = layers[1].Item
			edge, _ = m.project.Transition(right.ID)
		}
		for _, l := range layers {
			c := l.Item
			if !l.Audible() {
				continue
			}
			src := m.source(c)
			if src == nil {
				return apptext.Error("混音缺少轨道原声")
			}
			var file io.ReaderAt = src
			position := int64(c.SourceStart())*frameSamples/100 + int64(frame-c.Start)*frameSamples
			if stretched := m.stretched[c.ID]; stretched != nil {
				file = stretched
				position = int64(frame-c.Start) * frameSamples
			} else if c.Reversed {
				file = reversePCM{src, int64(c.SourceStart()+c.SourceSpan()) * frameSamples / 100 * 4}
				position = int64(frame-c.Start) * frameSamples
			}
			if err := readPCM(file, raw, (position+int64(offset))*4); err != nil {
				return err
			}
			for i := range count {
				at := float64(frame-c.Start) + float64(offset+i)/frameSamples
				gain := c.AudioGain(at, c.ID == edge.Left)
				if edge.Frames > 0 && c.Track == 0 {
					weight := clampUnit((float64(frame-right.Start) + float64(offset+i)/frameSamples) / float64(edge.Frames-1))
					if c.ID == edge.Left {
						weight = 1 - weight
					}
					gain *= weight
				}
				for ch := range 2 {
					value := int16(binary.LittleEndian.Uint16(raw[i*4+ch*2:]))
					mix[i*2+ch] += float64(value) * gain
				}
			}
		}
		for i, value := range mix {
			dst[i] = int16(max(-32768, min(32767, math.Round(value))))
		}
		dst = dst[count*2:]
		m.sample += count
	}
	return nil
}

func readPCM(src io.ReaderAt, dst []byte, offset int64) error {
	n, err := src.ReadAt(dst, offset)
	if errors.Is(err, io.EOF) {
		clear(dst[n:])
		return nil
	}
	return err
}

func clampUnit(n float64) float64 { return max(0, min(1, n)) }

func prepareMix(ctx context.Context, p edit.Project, paths map[int]string, from int) (string, error) {
	samples := (p.Length() - from) * frameSamples
	if int64(samples)*4 > maxPCM {
		return "", apptext.Error("播放混音暂存超过 640 MiB")
	}
	m, err := newSampleMixer(ctx, p, paths, from)
	if err != nil {
		return "", err
	}
	defer m.close()
	f, err := os.CreateTemp("", ".onecut-mix-*.pcm")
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
	raw := make([]byte, 8192)
	pcm := make([]int16, len(raw)/2)
	for remaining := samples; remaining > 0; {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n := min(remaining, len(pcm)/2)
		if err := m.take(pcm[:n*2]); err != nil {
			return "", err
		}
		if _, err := binary.Encode(raw[:n*4], binary.LittleEndian, pcm[:n*2]); err != nil {
			return "", err
		}
		if _, err := f.Write(raw[:n*4]); err != nil {
			return "", err
		}
		remaining -= n
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ok = true
	return f.Name(), nil
}

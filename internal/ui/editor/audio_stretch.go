//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

func stretchClipFile(ctx context.Context, path, dir string, item edit.Item, offset, frames int) (string, error) {
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, err := os.CreateTemp(dir, ".onecut-stretch-*.pcm")
	if err != nil {
		return "", err
	}
	var reader io.ReaderAt = src
	start := int64(item.SourceStart()) * frameSamples / 100
	if item.Reversed {
		reader = reversePCM{src, int64(item.SourceStart()+item.SourceSpan()) * frameSamples / 100 * 4}
		start = 0
	}
	from := item.SourceTravel(float64(offset))
	span := int64((item.SourceTravel(float64(offset+frames)) - from) * frameSamples)
	start += int64(from * frameSamples)
	position := func(at int) int64 {
		return int64((item.SourceTravel(float64(offset)+float64(at)/frameSamples) - from) * frameSamples)
	}
	err = errors.Join(stretchMappedPCM(ctx, reader, f, start, span, frames*frameSamples, position), f.Close())
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

const (
	stretchHop    = 480 // 10 ms at 48 kHz
	stretchGrain  = stretchHop * 2
	stretchSearch = 192
)

// reversePCM exposes a stereo source in playback order. Swapping complete
// samples keeps the two channels paired.
type reversePCM struct {
	src io.ReaderAt
	end int64
}

func (r reversePCM) ReadAt(p []byte, offset int64) (int, error) {
	n := int(min(int64(len(p)), max(0, r.end-offset)))
	clear(p[n:])
	if n == 0 {
		return len(p), nil
	}
	if err := readPCM(r.src, p[:n], r.end-offset-int64(n)); err != nil {
		return 0, err
	}
	for a, b := 0, n-4; a < b; a, b = a+4, b-4 {
		first := binary.LittleEndian.Uint32(p[a:])
		binary.LittleEndian.PutUint32(p[a:], binary.LittleEndian.Uint32(p[b:]))
		binary.LittleEndian.PutUint32(p[b:], first)
	}
	return len(p), nil
}

func (m *sampleMixer) stretch(ctx context.Context, from int) error {
	tail := make(map[int]int)
	for _, transition := range m.project.Transitions {
		tail[transition.Left] = transition.Frames
	}
	remaining := int64(maxPCM)
	for _, c := range m.project.Items {
		n := c.Duration + tail[c.ID]
		if c.Start+n <= from || c.Speed() == 100 && c.Curve == nil || !m.project.ItemAudible(c) {
			continue
		}
		src := m.source(c)
		if src == nil {
			return apptext.Error("变速缺少片段原声")
		}
		need := int64(n) * frameSamples * 4
		if need > remaining {
			return apptext.Error("变速原声缓存超过 640 MiB")
		}
		remaining -= need
		f, err := os.CreateTemp("", ".onecut-stretch-*.pcm")
		if err != nil {
			return err
		}
		if m.stretched == nil {
			m.stretched = make(map[int]*os.File)
		}
		m.stretched[c.ID] = f
		var reader io.ReaderAt = src
		start := int64(c.SourceStart()) * frameSamples / 100
		if c.Reversed {
			reader = reversePCM{src, int64(c.SourceStart()+c.SourceSpan()) * frameSamples / 100 * 4}
			start = 0
		}
		span := int64(c.SourceTravel(float64(n)) * frameSamples)
		if tail[c.ID] == 0 {
			span = int64(c.SourceSpan()) * frameSamples / 100
		}
		position := func(at int) int64 { return int64(c.SourceTravel(float64(at)/frameSamples) * frameSamples) }
		if err := stretchMappedPCM(ctx, reader, f, start, span, n*frameSamples, position); err != nil {
			return err
		}
	}
	return nil
}

// Waveform-similarity overlap-add aligns adjacent grains before crossfading.
// The analysis cursor follows source time while the synthesis hop stays fixed.
func stretchPCM(ctx context.Context, src io.ReaderAt, dst io.Writer, start, span int64, samples, rate int) error {
	return stretchMappedPCM(ctx, src, dst, start, span, samples, func(at int) int64 {
		return int64(at) * int64(rate) / 100
	})
}

func stretchMappedPCM(ctx context.Context, src io.ReaderAt, dst io.Writer, start, span int64, samples int, position func(int) int64) error {
	raw := make([]byte, (stretchGrain+2*stretchSearch)*4)
	in := make([]int16, len(raw)/2)
	tail := make([]int16, stretchHop*2)
	out := make([]byte, stretchHop*4)
	last := int64(0)
	for at := 0; at < samples; at += stretchHop {
		if err := ctx.Err(); err != nil {
			return err
		}
		nominal := position(at)
		// The last grain can overlap the preceding grain to keep its analysis
		// window inside the selected source, even at the 10x endpoint.
		end := max(0, span-stretchGrain)
		nominal = min(nominal, end)
		lo := max(0, nominal-stretchSearch, last)
		hi := max(lo, min(end, nominal+stretchSearch))
		if at == 0 {
			lo, hi = 0, 0
		}
		n := int(min(span-lo, hi-lo+stretchGrain))
		clear(in)
		if n > 0 {
			if err := readPCM(src, raw[:n*4], (start+lo)*4); err != nil {
				return err
			}
			for i := range n * 2 {
				in[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
			}
		}
		selected := 0
		if at > 0 {
			selected = alignGrain(tail, in, int(nominal-lo), int(hi-lo))
		}
		last = lo + int64(selected)
		grain := in[selected*2:][:stretchGrain*2]
		count := min(stretchHop, samples-at)
		for i := range count {
			for ch := range 2 {
				j := 2*i + ch
				value := int(grain[j])
				if at > 0 {
					value = (int(tail[j])*(stretchHop-i) + value*i) / stretchHop
				}
				binary.LittleEndian.PutUint16(out[j*2:], uint16(int16(value)))
			}
		}
		copy(tail, grain[stretchHop*2:])
		if _, err := dst.Write(out[:count*4]); err != nil {
			return err
		}
	}
	return nil
}

func alignGrain(tail, in []int16, nominal, end int) int {
	best, score := max(0, nominal), -math.MaxFloat64
	compare := func(off int) {
		var cross, energy float64
		for i := 0; i < stretchHop; i += 8 {
			a := float64(tail[i*2]) + float64(tail[i*2+1])
			b := float64(in[(off+i)*2]) + float64(in[(off+i)*2+1])
			cross += a * b
			energy += b * b
		}
		distance := float64(off - nominal)
		weight := cross/math.Sqrt(1+energy) - .01*math.Abs(distance)
		if weight > score {
			best, score = off, weight
		}
	}
	compare(best)
	for i := 0; i <= end; i += 4 {
		compare(i)
	}
	for i, stop := max(0, best-3), min(end, best+3); i <= stop; i++ {
		compare(i)
	}
	return best
}

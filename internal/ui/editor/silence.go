//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strings"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

// Use one RMS window per timeline frame. Require speech on both sides,
// preserve 150 ms around speech and ignore short internal pauses.
func silences(levels []float64, start int) []edit.Interval {
	const threshold = .010
	const guard = 5
	const minRun = 18
	first, last := -1, -1
	for i, rms := range levels {
		if rms >= threshold {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return nil
	}
	var out []edit.Interval
	run := -1
	for i := first; i <= last; i++ {
		if levels[i] < threshold {
			if run < 0 {
				run = i
			}
			continue
		}
		if run >= 0 && i-run >= minRun {
			out = append(out, edit.Interval{Start: start + run + guard, End: start + i - guard})
		}
		run = -1
	}
	return out
}

func scanSilences(ctx context.Context, path string, item edit.Item, progress func(float64)) ([]edit.Interval, error) {
	levels, err := pcmLevels(ctx, path, item, progress)
	if err != nil {
		return nil, err
	}
	return silences(levels, item.Start), nil
}

func pcmLevels(ctx context.Context, path string, item edit.Item, progress func(float64)) ([]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, frameSamples*4)
	levels := make([]float64, item.Duration)
	start := int64(item.SourceStart()) * frameSamples / 100
	for n := range levels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := readPCM(f, buf, (start+int64(n)*frameSamples)*4); err != nil {
			return nil, err
		}
		var sum float64
		for i := 0; i < len(buf); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
			sum += v * v
		}
		levels[n] = math.Sqrt(sum / float64(len(buf)/2))
		if n%15 == 0 {
			progress(float64(n+1) / float64(len(levels)))
		}
	}
	return levels, nil
}

func srtTime(frame int) string {
	ms := (int64(frame)*1000 + edit.FPS/2) / edit.FPS
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func srt(captions []edit.Caption) []byte {
	var b strings.Builder
	for i, c := range captions {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, srtTime(c.Start), srtTime(c.End), strings.TrimSpace(c.Text))
	}
	return []byte(b.String())
}

func pcmWAV(ctx context.Context, src, dst string, item edit.Item, progress func(float64)) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	// Decimate 48 kHz stereo to Whisper-compatible 16 kHz mono.
	n := item.Duration * frameSamples / 3
	var head [44]byte
	copy(head[:], "RIFF")
	binary.LittleEndian.PutUint32(head[4:], uint32(36+2*n))
	copy(head[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(head[16:], 16)
	binary.LittleEndian.PutUint16(head[20:], 1)
	binary.LittleEndian.PutUint16(head[22:], 1)
	binary.LittleEndian.PutUint32(head[24:], engine.SampleRate/3)
	binary.LittleEndian.PutUint32(head[28:], engine.SampleRate*2/3)
	binary.LittleEndian.PutUint16(head[32:], 2)
	binary.LittleEndian.PutUint16(head[34:], 16)
	copy(head[36:], "data")
	binary.LittleEndian.PutUint32(head[40:], uint32(2*n))
	if _, err = out.Write(head[:]); err != nil {
		return err
	}
	raw, mono := make([]byte, 4096*12), make([]byte, 4096*2)
	start := int64(item.SourceStart()) * frameSamples / 100 * 4
	for at := 0; at < n; {
		if err := ctx.Err(); err != nil {
			return err
		}
		count := min(n-at, len(mono)/2)
		if err := readPCM(in, raw[:count*12], start+int64(at)*12); err != nil {
			return err
		}
		for i := range count {
			total := 0
			for j := range 6 {
				total += int(int16(binary.LittleEndian.Uint16(raw[i*12+j*2:])))
			}
			binary.LittleEndian.PutUint16(mono[i*2:], uint16(int16(total/6)))
		}
		if _, err := out.Write(mono[:count*2]); err != nil {
			return err
		}
		at += count
		progress(float64(at) / float64(n))
	}
	return out.Close()
}

//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/cmplx"
	"slices"

	"onecut/internal/core/apptext"
)

func detectBeats(ctx context.Context, input io.Reader) ([]int, error) {
	const hop = 240 // 5 ms at 48 kHz
	var raw [hop * 4]byte
	var beats []int
	var baseline, previous float64
	last := -5760
	for at := 0; ; at += hop {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(input, raw[:])
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		if n%4 != 0 {
			return nil, apptext.Error("音频 PCM 帧不完整")
		}
		var energy float64
		for i := 0; i < n; i += 2 {
			x := float64(int16(binary.LittleEndian.Uint16(raw[i:]))) / 32768
			energy += x * x
		}
		energy = math.Sqrt(energy / (hop * 2))
		if delta := energy - previous; delta > max(.015, baseline*.65) && energy > baseline*1.35 && at-last >= 5760 {
			beats = append(beats, at)
			last = at
		}
		baseline += .035 * (energy - baseline)
		previous = energy
		if err != nil {
			return beats, nil
		}
	}
}

const noiseWindow = 1024
const noiseHop = noiseWindow / 2

func denoisePCM(ctx context.Context, input io.Reader, output io.Writer, strength int) error {
	if strength < 0 || strength > 100 {
		return apptext.Error("降噪强度无效")
	}
	var window [noiseWindow]float64
	for i := range window {
		window[i] = math.Sin(math.Pi * (float64(i) + .5) / noiseWindow)
	}
	var raw [noiseHop * 4]byte
	var previous, next, overlap [2][noiseHop]float64
	var spectrum [noiseWindow]complex128
	var magnitudes, sorted [noiseHop + 1]float64
	previousBytes, outputBytes := 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(input, raw[:])
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		if n%4 != 0 {
			return apptext.Error("音频 PCM 帧不完整")
		}
		if n == 0 && previousBytes == 0 {
			return nil
		}
		for ch := range 2 {
			for i := range noiseHop {
				x := float64(0)
				if i*4 < n {
					x = float64(int16(binary.LittleEndian.Uint16(raw[i*4+ch*2:])))
				}
				next[ch][i] = x
				spectrum[i] = complex(previous[ch][i]*window[i], 0)
				spectrum[noiseHop+i] = complex(x*window[noiseHop+i], 0)
			}
			transformAudio(spectrum[:], false)
			for bin := range magnitudes {
				magnitudes[bin] = cmplx.Abs(spectrum[bin])
			}
			for start := 0; start <= noiseHop; start += 32 {
				end := min(noiseHop+1, start+32)
				band := sorted[start:end]
				copy(band, magnitudes[start:end])
				slices.Sort(band)
				floor := band[len(band)/2]
				if end == noiseHop+1 {
					floor = sorted[noiseHop-16]
				}
				for bin := start; bin < end; bin++ {
					ratio := floor / max(1, magnitudes[bin])
					gain := 1 - float64(strength)/100*min(.92, 2.6*ratio*ratio)
					spectrum[bin] *= complex(gain, 0)
					if bin > 0 && bin < noiseHop {
						spectrum[noiseWindow-bin] = cmplx.Conj(spectrum[bin])
					}
				}
			}
			transformAudio(spectrum[:], true)
			for i := range noiseHop {
				x := real(spectrum[i])*window[i] + overlap[ch][i]
				binary.LittleEndian.PutUint16(raw[i*4+ch*2:], uint16(int16(max(-32768, min(32767, math.Round(x))))))
				overlap[ch][i] = real(spectrum[noiseHop+i]) * window[noiseHop+i]
			}
		}
		outputBytes, previousBytes = previousBytes, n
		previous = next
		if outputBytes > 0 {
			if written, err := output.Write(raw[:outputBytes]); err != nil {
				return err
			} else if written != outputBytes {
				return io.ErrShortWrite
			}
		}
	}
}

func transformAudio(bins []complex128, inverse bool) {
	for i, j := 1, 0; i < len(bins); i++ {
		bit := len(bins) >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			bins[i], bins[j] = bins[j], bins[i]
		}
	}
	angle := -2 * math.Pi
	if inverse {
		angle = -angle
	}
	for size := 2; size <= len(bins); size *= 2 {
		phase := cmplx.Rect(1, angle/float64(size))
		for start := 0; start < len(bins); start += size {
			f := complex(1, 0)
			for j := range size / 2 {
				a, b := start+j, start+j+size/2
				u, v := bins[a], bins[b]*f
				bins[a], bins[b] = u+v, u-v
				f *= phase
			}
		}
	}
	if inverse {
		for i := range bins {
			bins[i] /= complex(float64(len(bins)), 0)
		}
	}
}

//go:build cgo && (windows || (linux && !android))

package engine

import (
	"errors"

	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gen2brain/malgo"

	"onecut/internal/core/apptext"
)

const sampleBytes = 4

type openedSpan struct {
	file *os.File
	PlaybackSpan
}

type Playback struct {
	context *malgo.AllocatedContext
	device  *malgo.Device
	files   map[string]*os.File
	spans   []openedSpan
	index   int
	offset  int64
	total   int64
	queued  int64
	played  atomic.Int64
	trace   bool
	clockMu sync.Mutex
	clockAt time.Time
}

func StartPlayback(path string, ranges []int64) (*Playback, error) {
	if len(ranges)%2 != 0 {
		return nil, errors.New("invalid playback ranges")
	}
	spans := make([]PlaybackSpan, 0, len(ranges)/2)
	for i := 0; i < len(ranges); i += 2 {
		spans = append(spans, PlaybackSpan{Path: path, Start: ranges[i], Count: ranges[i+1]})
	}
	return StartPlaybackSpans(spans)
}

func StartPlaybackSpans(spans []PlaybackSpan) (result *Playback, err error) {
	if len(spans) == 0 {
		return nil, errors.New("empty playback ranges")
	}
	p := &Playback{files: make(map[string]*os.File), trace: os.Getenv("ONECUT_PLAYBACK_TRACE") != ""}
	defer func() {
		if err != nil {
			p.Close()
		}
	}()
	for _, span := range spans {
		if span.Start < 0 || span.Count <= 0 || span.Start > math.MaxInt64/sampleBytes-span.Count ||
			p.total > math.MaxInt64-span.Count {
			return nil, errors.New("invalid playback range")
		}
		f := p.files[span.Path]
		if f == nil && span.Path != "" {
			f, err = os.Open(span.Path)
			if err != nil {
				return nil, err
			}
			p.files[span.Path] = f
		}
		p.spans = append(p.spans, openedSpan{f, span})
		p.total += span.Count
	}
	p.context, err = malgo.InitContext(audioBackends, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, apptext.Errorf("无法打开系统音频: %w", err)
	}
	config := malgo.DefaultDeviceConfig(malgo.Playback)
	config.Playback.Format = malgo.FormatS16
	config.Playback.Channels = 2
	config.SampleRate = SampleRate
	config.PeriodSizeInFrames = 480
	p.device, err = malgo.InitDevice(p.context.Context, config, malgo.DeviceCallbacks{Data: p.fill})
	if err != nil {
		return nil, apptext.Errorf("无法打开音频设备: %w", err)
	}
	if err := p.device.Start(); err != nil {
		return nil, apptext.Errorf("无法开始播放: %w", err)
	}
	return p, nil
}

func (p *Playback) fill(output, _ []byte, frames uint32) {
	// The previous block has left the callback. Keep the clock one block
	// behind the write cursor so the UI does not end playback prematurely.
	played := min(p.queued, p.total)
	if p.trace {
		p.clockMu.Lock()
		if p.clockAt.IsZero() || played != p.played.Load() {
			p.clockAt = time.Now()
		}
		p.played.Store(played)
		p.clockMu.Unlock()
	} else {
		p.played.Store(played)
	}
	clear(output)
	left := int64(frames)
	for left > 0 && p.index < len(p.spans) {
		span := p.spans[p.index]
		n := min(left, span.Count-p.offset)
		if span.file != nil {
			_, _ = span.file.ReadAt(output[:n*sampleBytes], (span.Start+p.offset)*sampleBytes)
		}
		output = output[n*sampleBytes:]
		p.queued += n
		left -= n
		p.offset += n
		if p.offset == span.Count {
			p.index++
			p.offset = 0
		}
	}
}

func (p *Playback) Position() int64 { return p.played.Load() }

func (p *Playback) TracePosition() (int64, time.Time) {
	p.clockMu.Lock()
	defer p.clockMu.Unlock()
	return p.played.Load(), p.clockAt
}

func (p *Playback) Close() {
	if p.device != nil {
		p.device.Uninit()
		p.device = nil
	}
	if p.context != nil {
		_ = p.context.Uninit()
		p.context.Free()
		p.context = nil
	}
	for _, f := range p.files {
		_ = f.Close()
	}
	clear(p.files)
}

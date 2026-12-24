//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"onecut/internal/core/engine"
)

type playbackTraceFrame struct {
	prepared, submitted, deadline time.Time
	work                          time.Duration
	backend                       string
}

type playbackTraceRow struct {
	Frame       int    `json:"frame"`
	DeadlineNS  int64  `json:"deadline_ns"`
	PreparedNS  *int64 `json:"prepared_ns"`
	PrepareNS   int64  `json:"prepare_ns"`
	SubmittedNS int64  `json:"submitted_ns"`
	Submitted   bool   `json:"submitted"`
	Repeated    bool   `json:"repeated"`
	Backend     string `json:"backend,omitempty"`
}

type playbackTrace struct {
	start, end, elapsed int
	origin              time.Time
	mu                  sync.Mutex
	frames              map[int]playbackTraceFrame
}

func newPlaybackTrace(start, end int) *playbackTrace {
	return &playbackTrace{start: start, end: end, frames: make(map[int]playbackTraceFrame)}
}

func (t *playbackTrace) prepare(frame int, at time.Time, work time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frames != nil {
		r := t.frames[frame]
		if r.prepared.IsZero() {
			r.prepared, r.work = at, work
			t.frames[frame] = r
		}
	}
}

func (t *playbackTrace) submit(frame int, at time.Time, backend string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frames != nil {
		r := t.frames[frame]
		if r.submitted.IsZero() {
			r.submitted, r.backend = at, backend
			t.frames[frame] = r
		}
	}
}

func (t *playbackTrace) observe(samples int64, at time.Time) {
	if samples < 0 || at.IsZero() {
		return
	}
	// Reconstruct crossed deadlines from the audio sample clock, including
	// slots skipped by the UI. Keep a single origin for timestamps on disk.
	anchor := at.Add(-time.Duration(samples) * time.Second / engine.SampleRate)
	if t.origin.IsZero() {
		t.origin = anchor
	}
	elapsed := min(int(samples/frameSamples), t.end-t.start)
	t.mu.Lock()
	defer t.mu.Unlock()
	for t.elapsed < elapsed {
		frame := t.start + t.elapsed
		r := t.frames[frame]
		t.elapsed++
		r.deadline = anchor.Add(time.Duration(t.elapsed) * frameSamples * time.Second / engine.SampleRate)
		t.frames[frame] = r
	}
}

func (t *playbackTrace) finish() []playbackTraceRow {
	t.mu.Lock()
	defer t.mu.Unlock()
	rows := make([]playbackTraceRow, 0, t.elapsed)
	for frame := t.start; frame < t.start+t.elapsed; frame++ {
		r := t.frames[frame]
		row := playbackTraceRow{Frame: frame, DeadlineNS: r.deadline.Sub(t.origin).Nanoseconds(), PrepareNS: r.work.Nanoseconds(),
			Submitted: !r.submitted.IsZero(), Repeated: r.submitted.IsZero() || r.submitted.After(r.deadline), Backend: r.backend}
		if !r.prepared.IsZero() {
			prepared := r.prepared.Sub(t.origin).Nanoseconds()
			row.PreparedNS = &prepared
		}
		if row.Submitted {
			row.SubmittedNS = r.submitted.Sub(t.origin).Nanoseconds()
		}
		rows = append(rows, row)
	}
	t.frames = nil
	return rows
}

type playbackTraceFile struct {
	path   string
	mu     sync.Mutex
	writes sync.WaitGroup
	index  int
}

// EnablePlaybackTrace appends one JSON line per playback to path.
func (c *Controller) EnablePlaybackTrace(path string) {
	if path != "" {
		c.traceFile = &playbackTraceFile{path: path}
	}
}

func (c *Controller) startPlayback(play playbackClock, head int) {
	c.play, c.playStart = play, head
	c.events.inbox.Notify()
	c.events.transport.Notify()
	if c.traceFile != nil {
		c.trace = newPlaybackTrace(head, c.Length)
		if c.traceDrawnSeq != 0 && c.traceDrawnSeq == c.serial && c.traceDrawnFrame == head {
			c.trace.submit(head, c.traceDrawnAt, c.traceDrawnBackend)
		}
	}
	c.needPicture()
}

func (c *Controller) playPosition() int64 {
	if c.trace == nil {
		return c.play.Position()
	}
	var position int64
	var at time.Time
	if clock, ok := c.play.(interface{ TracePosition() (int64, time.Time) }); ok {
		position, at = clock.TracePosition()
	} else {
		position, at = c.play.Position(), time.Now()
	}
	c.trace.observe(position, at)
	return position
}

func (c *Controller) tracePreviewDraw(backend string) {
	if c.traceFile == nil || c.PictureSeq != c.serial || c.PictureSeq == c.traceDrawnSeq {
		return
	}
	at := time.Now()
	c.traceDrawnSeq, c.traceDrawnFrame, c.traceDrawnAt, c.traceDrawnBackend = c.PictureSeq, c.Head, at, backend
	if c.trace != nil {
		c.trace.submit(c.Head, at, backend)
	}
}

func (c *Controller) finishPlaybackTrace() {
	trace := c.trace
	if trace == nil {
		return
	}
	c.trace = nil
	file := c.traceFile
	file.index++
	record := struct {
		Playback int                `json:"playback"`
		Draft    string             `json:"draft"`
		Short    int                `json:"preview_short"`
		Origin   time.Time          `json:"origin"`
		Frames   []playbackTraceRow `json:"frames"`
	}{file.index, filepath.Base(c.path), c.PreviewShort, trace.origin, trace.finish()}
	file.writes.Go(func() {
		file.mu.Lock()
		defer file.mu.Unlock()
		out, err := os.OpenFile(file.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err == nil {
			err = errors.Join(json.NewEncoder(out).Encode(record), out.Close())
		}
		if err != nil {
			log.Printf("OneCut playback trace: %v", err)
		}
	})
}

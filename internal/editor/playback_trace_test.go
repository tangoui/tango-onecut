//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"testing"
	"time"
)

func TestPlaybackTraceDeadlines(t *testing.T) {
	start := time.Now()
	trace := newPlaybackTrace(10, 20)
	trace.prepare(10, start.Add(5*time.Millisecond), 3*time.Millisecond)
	trace.submit(10, start.Add(8*time.Millisecond), "test")
	trace.submit(10, start.Add(24*time.Millisecond), "test")
	trace.prepare(12, start.Add(88*time.Millisecond), 9*time.Millisecond)
	trace.submit(12, start.Add(101*time.Millisecond), "test")
	trace.observe(3*frameSamples, start.Add(100*time.Millisecond))
	rows := trace.finish()
	if len(rows) != 3 {
		t.Fatalf("got %d frames, want 3 completed slots", len(rows))
	}
	if rows[0].Repeated || rows[0].SubmittedNS != int64(8*time.Millisecond) || rows[0].PrepareNS != int64(3*time.Millisecond) {
		t.Errorf("first on-time submission was lost: %+v", rows[0])
	}
	if !rows[1].Repeated || rows[1].PreparedNS != nil || rows[1].Submitted {
		t.Errorf("skipped frame lost its empty slot: %+v", rows[1])
	}
	if !rows[2].Repeated || !rows[2].Submitted || rows[2].DeadlineNS != int64(100*time.Millisecond) {
		t.Errorf("submission after the deadline was not counted: %+v", rows[2])
	}
}

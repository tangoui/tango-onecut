//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"
)

func TestAudioToolsSignal(t *testing.T) {
	const rate = 48000
	raw := make([]byte, rate*4)
	for _, at := range []int{5830, 16830, 29420, 40010} {
		for i := range 125 {
			binary.LittleEndian.PutUint16(raw[(at+i)*4:], 25000)
		}
	}
	beats, err := detectBeats(context.Background(), bytes.NewReader(raw))
	if err != nil || len(beats) != 4 {
		t.Fatalf("beats: %v, %v", beats, err)
	}
	for i, want := range []int{5830, 16830, 29420, 40010} {
		if abs := math.Abs(float64(beats[i] - want)); abs > rate*.020 {
			t.Fatalf("beat %d is %g ms from the onset", i, abs/rate*1000)
		}
	}
	noise := rand.New(rand.NewPCG(42, 87))
	for i := range rate {
		clean := 6500 * math.Sin(2*math.Pi*450*float64(i)/rate)
		n := float64(noise.IntN(12000) - 6000)
		for ch := range 2 {
			binary.LittleEndian.PutUint16(raw[i*4+ch*2:], uint16(int16(clean+n)))
		}
	}
	var out bytes.Buffer
	start := time.Now()
	if err := denoisePCM(context.Background(), bytes.NewReader(raw), &out, 100); err != nil || out.Len() != len(raw) {
		t.Fatalf("denoise bytes=%d, err=%v", out.Len(), err)
	}
	t.Logf("denoise one second of stereo PCM in %s", time.Since(start))
	var before, after float64
	for i := range rate {
		clean := 6500 * math.Sin(2*math.Pi*450*float64(i)/rate)
		x := float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) - clean
		y := float64(int16(binary.LittleEndian.Uint16(out.Bytes()[i*4:]))) - clean
		before, after = before+x*x, after+y*y
	}
	db := 10 * math.Log10(before/after)
	t.Logf("synthetic signal SNR improvement %.2f dB", db)
	if db < 3 {
		t.Fatalf("denoise improved SNR by %.2f dB, want at least 3 dB", db)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	if err := denoisePCM(ctx, bytes.NewReader(raw), &out, 100); !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatalf("cancel bytes=%d, err=%v", out.Len(), err)
	}
}

func TestVoiceoverUsesStartPlayhead(t *testing.T) {
	c := NewController()
	t.Cleanup(c.Close)
	if err := c.NewDraft(filepath.Join(t.TempDir(), "voice.yijian")); err != nil {
		t.Fatal(err)
	}
	c.Head = 37
	started := make(chan struct{})
	c.startVoiceover(func(_ context.Context, write func([]byte)) (func(), error) {
		write(make([]byte, 48000*4/2))
		close(started)
		return func() {}, nil
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("simulated microphone did not start")
	}
	c.Head = 50
	c.stopVoiceover(false)
	select {
	case <-c.voiceover.done:
	case <-time.After(2 * time.Second):
		t.Fatal("simulated microphone did not stop")
	}
	c.pollVoiceover()
	p := c.Project()
	if len(p.Items) != 1 || p.Items[0].Start != 37 || p.Items[0].Duration != 15 || p.Items[0].Track == 0 {
		t.Fatalf("voiceover was not placed at the recording start: %+v", p.Items)
	}
	if !c.CanUndo() {
		t.Fatal("voiceover cannot be undone")
	}
}

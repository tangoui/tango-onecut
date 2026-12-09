//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/input"

	"onecut/internal/core/edit"
)

func TestPhase2TimelineMeasurements(t *testing.T) {
	dir := phase2Dir(t)
	if os.Getenv("YIJIAN_PHASE2_PERF") == "" {
		t.Skip("enable sequential performance run separately")
	}
	phase0 := os.Getenv("YIJIAN_PHASE0_REPORT")
	f, err := os.Create(filepath.Join(dir, "performance.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	write := func(values ...any) {
		t.Helper()
		row := make([]string, len(values))
		for i, value := range values {
			row[i] = fmt.Sprint(value)
		}
		if err := w.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	write("kind", "source", "sample", "ns", "match", "heap_alloc_bytes", "go_sys_bytes")
	for _, codec := range []string{"h264", "hevc"} {
		path := filepath.Join(phase0, "source-"+codec+".mp4")
		q := fixtureQueries(t, filepath.Join(phase0, "seek-"+codec+".csv"))
		refs := referenceFrames(t, path)
		v, err := newPreview(path)
		if err != nil {
			t.Fatal(err)
		}
		p, err := makeProxy(context.Background(), path, dir)
		if err != nil {
			v.close()
			t.Fatal(err)
		}
		for _, mode := range []string{"source_random", "proxy_random"} {
			raw := make([]byte, previewBytes)
			for i, q := range q {
				now := time.Now()
				var pts int64
				if mode == "proxy_random" {
					pts, err = p.read(int64(q.target), raw)
				} else {
					pts, err = v.source.reader.At(int64(q.target), true, raw)
				}
				elapsed := time.Since(now)
				if err != nil {
					t.Fatal(err)
				}
				match := pts == q.pts && sha256.Sum256(frameImage(raw).Pix) == refs[q.frame].hash
				write(mode, codec, i, elapsed.Nanoseconds(), match, 0, 0)
				if !match {
					t.Fatalf("%s %s frame %d", mode, codec, q.frame)
				}
			}
		}
		p.close()
		v.close()
	}
	measureLongProject(t, dir, write)
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
}

func measureLongProject(t *testing.T, dir string, write func(...any)) {
	const clips = 1200
	p := edit.New("1-hour stress draft")
	p.Lanes = 2
	p.Assets = []edit.Asset{{ID: 1, Path: filepath.Join(dir, "source-a.mov"), Frames: 270}, {ID: 2, Path: filepath.Join(dir, "source-b.mov"), Frames: 180}}
	p.NextID = 3
	for i := range clips {
		p.Items = append(p.Items, edit.Item{ID: p.NextID, Asset: 1 + i%2, Start: 90 * i, In: i % 60, Duration: 90})
		p.NextID++
	}
	for i := range clips / 3 {
		n := i * 3
		p.Items = append(p.Items, edit.Item{ID: p.NextID, Asset: 2, Track: 1, Start: n*90 + 10, Duration: 35, Anchor: p.Items[n].ID})
		p.NextID++
	}
	e := NewController()
	defer e.Close()
	e.open(filepath.Join(dir, "long.yijian"), p)
	defer os.Remove(e.DraftPath())
	v := &View{Editor: e}
	d, fence, closeDriver, backend, err := newDrawDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	e.SetWake(d.Runner().Invalidate)
	d.Frame()
	waitFrame(t, d, func() bool { return e.ProxyReady && e.PictureSeq == e.serial })
	for i := range 40 {
		track := &v.timelineUI
		track.offset = float64((i * 29 % clips) * 90)
		d.Frame()
		origin := geom.Pt(track.x(int(track.offset)+18), track.rect.Y+rulerHeight+laneHeight/2)
		d.Inject(input.Pointer{Kind: input.Press, Pos: origin})
		d.Frame()
		for j := range 4 {
			now := time.Now()
			d.Inject(input.Pointer{Kind: input.Move, Pos: geom.Pt(origin.X+float32((j+1)*9), origin.Y+5)})
			d.Frame()
			if err := fence(); err != nil {
				t.Fatal(err)
			}
			write("drag_motion", backend, i*4+j, time.Since(now).Nanoseconds(), true, 0, 0)
		}
		d.Inject(input.Pointer{Kind: input.Cancel, Pos: origin})
		d.Frame()
	}
	if e.CanUndo() || e.Project().Length() != 108000 {
		t.Fatal("cancelled drags mutated the project")
	}
	var stats runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&stats)
	write("memory_after_160_drag_moves", backend, 0, 0, true, stats.HeapAlloc, stats.Sys)
	t.Logf("1200 main + 400 bound side clips, 1 hour, Go heap %.1f MiB and Go runtime memory %.1f MiB",
		float64(stats.HeapAlloc)/(1<<20), float64(stats.Sys)/(1<<20))
}

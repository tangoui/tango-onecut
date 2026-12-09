//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/tangoui/tango/ui"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

type query struct {
	frame, target int
	pts           int64
}

func fixtureQueries(t *testing.T, path string) []query {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	toInt := func(s string) int {
		i, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	out := make([]query, 0, len(rows)-1)
	for _, row := range rows[1:] {
		out = append(out, query{toInt(row[0]), toInt(row[1]), int64(toInt(row[2]))})
	}
	if len(out) != 120 {
		t.Fatalf("wanted 120 phase 0 queries, got %d", len(out))
	}
	return out
}

type refFrame struct {
	pts  int64
	hash [32]byte
}

func referenceFrames(t *testing.T, path string) []refFrame {
	t.Helper()
	r, err := engine.OpenReaderSize(path, previewWidth, previewHeight)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var out []refFrame
	raw := make([]byte, previewBytes)
	for {
		pts, err := r.Next(raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, refFrame{pts, sha256.Sum256(frameImage(raw).Pix)})
	}
	return out
}

func TestPhase1SeekMeasurements(t *testing.T) {
	report, _ := phaseReport(t)
	phase0 := os.Getenv("YIJIAN_PHASE0_REPORT")
	if phase0 == "" {
		t.Skip("set YIJIAN_PHASE0_REPORT to the phase 0 report directory")
	}
	filename := os.Getenv("YIJIAN_SEEK_OUTPUT")
	if filename == "" {
		filename = "seek.csv"
	}
	f, err := os.Create(filepath.Join(report, filepath.Base(filename)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	if err := w.Write([]string{"codec", "mode", "frame", "target_us", "pts_us", "open_ns", "seek_ns", "hash_match"}); err != nil {
		t.Fatal(err)
	}
	for _, codec := range []string{"h264", "hevc"} {
		t.Run(codec, func(t *testing.T) {
			source := filepath.Join(phase0, "source-"+codec+".mp4")
			queries := fixtureQueries(t, filepath.Join(phase0, "seek-"+codec+".csv"))
			refs := referenceFrames(t, source)
			write := func(mode string, q query, pts int64, open, elapsed time.Duration, match bool) {
				t.Helper()
				if err := w.Write([]string{codec, mode, fmt.Sprint(q.frame), fmt.Sprint(q.target), fmt.Sprint(pts),
					fmt.Sprint(open.Nanoseconds()), fmt.Sprint(elapsed.Nanoseconds()), fmt.Sprint(match)}); err != nil {
					t.Fatal(err)
				}
				if pts != q.pts || pts != refs[q.frame].pts || !match {
					t.Fatalf("%s frame %d target %d: got PTS %d, want %d, hash match %v", mode, q.frame, q.target, pts, q.pts, match)
				}
			}
			if os.Getenv("YIJIAN_SEEK_UI_ONLY") != "" {
				measureDraw(t, codec, source, queries, refs, write)
				return
			}
			raw := make([]byte, previewBytes)
			warm, err := engine.OpenReaderSize(source, previewWidth, previewHeight)
			if err != nil {
				t.Fatal(err)
			}
			defer warm.Close()
			for _, mode := range []string{"original-fresh-decoder", "original-reused-decoder"} {
				for _, q := range queries {
					r := warm
					var open time.Duration
					if mode == "original-fresh-decoder" {
						start := time.Now()
						r, err = engine.OpenReaderSize(source, previewWidth, previewHeight)
						open = time.Since(start)
						if err != nil {
							t.Fatal(err)
						}
					}
					start := time.Now()
					pts, err := r.At(int64(q.target), true, raw)
					elapsed := time.Since(start)
					if r != warm {
						r.Close()
					}
					if err != nil {
						t.Fatal(err)
					}
					write(mode, q, pts, open, elapsed, sha256.Sum256(frameImage(raw).Pix) == refs[q.frame].hash)
				}
			}
			now := time.Now()
			store, err := makeProxy(context.Background(), source, report)
			if err != nil {
				t.Fatal(err)
			}
			defer store.close()
			stat, err := store.file.Stat()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s proxy built in %s, %d bytes, %d frames", codec, time.Since(now), stat.Size(), len(store.frames))
			for _, mode := range []string{"proxy-fresh-handle", "proxy-reused-handle"} {
				for _, q := range queries {
					reader := store
					var open time.Duration
					if mode == "proxy-fresh-handle" {
						start := time.Now()
						file, err := os.Open(store.file.Name())
						open = time.Since(start)
						if err != nil {
							t.Fatal(err)
						}
						reader = &proxy{file: file, frames: store.frames}
					}
					start := time.Now()
					pts, err := reader.read(int64(q.target), raw)
					elapsed := time.Since(start)
					if reader != store {
						reader.file.Close()
					}
					if err != nil {
						t.Fatal(err)
					}
					write(mode, q, pts, open, elapsed, sha256.Sum256(frameImage(raw).Pix) == refs[q.frame].hash)
				}
			}
			preview, err := newPreview(source)
			if err != nil {
				t.Fatal(err)
			}
			defer preview.source.reader.Close()
			preview.proxy = store
			for _, q := range queries {
				preview.cache = nil
				// Simulate an idle worker prefetching the next playhead
				// frame after an adjacent step. The random tests above
				// bypass this cache and use the raw phase 0 timestamps.
				target := engine.TargetUS(q.frame)
				if _, err := preview.at(target, true); err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				pic, err := preview.at(target, true)
				elapsed := time.Since(start)
				if err != nil {
					t.Fatal(err)
				}
				q.target = int(target)
				write("neighbor-prefetched-hit", q, pic.pts, 0, elapsed, sha256.Sum256(pic.img.Pix) == refs[q.frame].hash)
			}
			measureDraw(t, codec, source, queries, refs, write)
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
}

var newDrawDriver = func(page func(*ui.Context), options ui.DriverOptions) (*ui.Driver, func() error, func(), string, error) {
	return ui.NewDriver(page, options), func() error { return nil }, func() {}, "ui", nil
}

var readGPUPreview func() (*image.RGBA, error)

func measureDraw(t *testing.T, codec, source string, queries []query, refs []refFrame,
	write func(string, query, int64, time.Duration, time.Duration, bool),
) {
	t.Helper()
	e := NewController()
	defer e.Close()
	v := &View{Editor: e}
	d, fence, closeDriver, prefix, err := newDrawDriver(v.Page, ui.DriverOptions{Width: 1160, Height: 760, Theme: Theme(), Accessibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDriver()
	e.SetWake(d.Runner().Invalidate)
	p := edit.New("seek acceptance")
	p.Source, p.SourceFrames, p.Clips = source, 360, []edit.Clip{{In: 0, Out: 360}}
	e.history = edit.NewHistory(p)
	e.path = filepath.Join(t.TempDir(), "seek-fixture.yijian")
	e.stamps = sourceStamps(e.Project().Assets)
	e.Source, e.Length = source, p.Length()

	for _, useProxy := range []bool{false, true} {
		mode := prefix + "-original-no-proxy"
		if useProxy {
			mode = prefix + "-proxy-no-prefetch"
		}
		ctx, cancel := context.WithCancel(context.Background())
		s := &session{in: make(chan request, 1), out: make(chan update, 16), cancel: cancel, done: make(chan struct{})}
		e.session = s
		r, err := newPreview(source)
		if err != nil {
			t.Fatal(err)
		}
		if useProxy {
			r.proxy, err = makeProxy(ctx, source, "")
			if err != nil {
				r.close()
				t.Fatal(err)
			}
		}
		go func() {
			defer close(s.done)
			defer r.close()
			for {
				select {
				case <-ctx.Done():
					return
				case op := <-s.in:
					target, _ := sourceTime(op.project, op.frame, r.source.info)
					pic, err := r.at(target, false)
					s.out <- update{frame: pic, serial: op.serial, err: err}
					d.Runner().Invalidate()
				}
			}
		}()
		e.Seek(1)
		d.Frame()
		waitFrame(t, d, func() bool { return v.LastDrawnSeq == e.serial && e.Picture != nil })
		for _, q := range queries {
			if e.Head == q.frame {
				e.Seek((q.frame + 180) % 360)
				waitFrame(t, d, func() bool { return v.LastDrawnSeq == e.serial })
			}
			now := time.Now()
			seekUI(t, d, q.frame)
			if e.Head != q.frame {
				t.Fatalf("%s UI playhead = %d, want %d", codec, e.Head, q.frame)
			}
			waitFrame(t, d, func() bool { return v.LastDrawnSeq == e.serial && e.Picture != nil })
			if err := fence(); err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(now)
			q.target = int(engine.TargetUS(q.frame))
			write(mode, q, e.PicturePTS, 0, elapsed, sha256.Sum256(e.Picture.Pix) == refs[q.frame].hash)
		}
		cancel()
		<-s.done
		e.session = nil
	}
}

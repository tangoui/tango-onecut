//go:build darwin && cgo

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"onecut/internal/core/engine"
)

func main() {
	dir := flag.String("dir", "", "path to fixtures and measurement output")
	flag.Parse()
	if *dir == "" {
		log.Fatal("-dir is required")
	}
	if err := run(*dir); err != nil {
		log.Fatal(err)
	}
}

type decoded struct {
	PTS int64
	SHA [32]byte
}

func writeCSV(path string, header []string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	err = w.WriteAll(append([][]string{header}, rows...))
	return errors.Join(err, f.Close())
}

func run(dir string) error {
	a := filepath.Join(dir, "source-h264.mp4")
	b := filepath.Join(dir, "source-hevc.mp4")
	for _, item := range []struct{ key, path string }{{"h264", a}, {"hevc", b}} {
		if err := benchmarkDecode(dir, item.key, item.path); err != nil {
			return err
		}
	}
	if err := benchmarkPreview(dir, a, b); err != nil {
		return err
	}
	return exportEdit(dir, a, b)
}

func baseline(r *engine.Reader, pixels []byte) ([]decoded, []time.Duration, error) {
	var frames []decoded
	var times []time.Duration
	for {
		start := time.Now()
		pts, err := r.Next(pixels)
		elapsed := time.Since(start)
		if errors.Is(err, io.EOF) {
			return frames, times, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if len(frames) > 0 && pts <= frames[len(frames)-1].PTS {
			return nil, nil, fmt.Errorf("non-increasing presentation PTS %d", pts)
		}
		frames = append(frames, decoded{pts, sha256.Sum256(pixels)})
		times = append(times, elapsed)
	}
}

func benchmarkDecode(dir, key, path string) error {
	pixels := make([]byte, engine.FrameBytes)
	r, err := engine.OpenReader(path)
	if err != nil {
		return err
	}
	ref, times, err := baseline(r, pixels)
	r.Close()
	if err != nil {
		return err
	}
	if len(ref) != 360 {
		return fmt.Errorf("%s: expected 360 frames, got %d", key, len(ref))
	}
	r, err = engine.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	rng := rand.New(rand.NewPCG(12, 5))
	indices := rng.Perm(len(ref))
	indices = append([]int{0, 59, 60, 119, 120, 359}, indices[:114]...)
	var seeks [][]string
	for _, index := range indices {
		target := ref[index].PTS + 1 + rng.Int64N(32_000)
		start := time.Now()
		pts, err := r.At(target, true, pixels)
		elapsed := time.Since(start)
		if err != nil {
			return fmt.Errorf("%s seek %d: %w", key, target, err)
		}
		hash := sha256.Sum256(pixels)
		seeks = append(seeks, []string{fmt.Sprint(index), fmt.Sprint(target), fmt.Sprint(ref[index].PTS),
			fmt.Sprint(pts), fmt.Sprint(elapsed.Nanoseconds()), fmt.Sprintf("%x", hash), fmt.Sprint(hash == ref[index].SHA)})
		if pts != ref[index].PTS || hash != ref[index].SHA {
			return fmt.Errorf("%s seek %d: got PTS %d, expected %d with matching pixels", key, target, pts, ref[index].PTS)
		}
	}
	var linear [][]string
	for i, frame := range ref {
		linear = append(linear, []string{fmt.Sprint(i), fmt.Sprint(frame.PTS), fmt.Sprint(times[i].Nanoseconds()), fmt.Sprintf("%x", frame.SHA)})
	}
	if err := writeCSV(filepath.Join(dir, "seek-"+key+".csv"),
		[]string{"expected_frame", "target_us", "expected_pts_us", "actual_pts_us", "ns", "sha256", "match"}, seeks); err != nil {
		return err
	}
	return writeCSV(filepath.Join(dir, "linear-"+key+".csv"), []string{"frame", "pts_us", "ns", "sha256"}, linear)
}

func cpuTime() (time.Duration, error) {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		return 0, err
	}
	return time.Duration(r.Utime.Nano()) + time.Duration(r.Stime.Nano()), nil
}

func benchmarkPreview(dir, a, b string) error {
	t, err := engine.OpenPreview(a, b)
	if err != nil {
		return err
	}
	defer t.Close()
	var rows, runs [][]string
	for run := range 3 {
		if err := t.Render(0); err != nil {
			return err
		}
		cpuBefore, err := cpuTime()
		if err != nil {
			return err
		}
		start := time.Now()
		for frame := range engine.PreviewFrames {
			begin := start.Add(time.Duration(frame) * time.Second / engine.FPS)
			end := start.Add(time.Duration(frame+1) * time.Second / engine.FPS)
			time.Sleep(time.Until(begin))
			now := time.Now()
			var cost time.Duration
			skipped := !now.Before(end)
			if !skipped {
				if err := t.Render(frame); err != nil {
					return err
				}
				cost = time.Since(now)
			}
			completed := time.Now()
			rows = append(rows, []string{fmt.Sprint(run + 1), fmt.Sprint(frame), fmt.Sprint(completed.Sub(start).Nanoseconds()),
				fmt.Sprint(cost.Nanoseconds()), fmt.Sprint(skipped || completed.After(end)), fmt.Sprint(skipped)})
		}
		time.Sleep(time.Until(start.Add(engine.PreviewFrames * time.Second / engine.FPS)))
		wall := time.Since(start)
		cpuAfter, err := cpuTime()
		if err != nil {
			return err
		}
		runs = append(runs, []string{fmt.Sprint(run + 1), fmt.Sprint(wall.Nanoseconds()), fmt.Sprint((cpuAfter - cpuBefore).Nanoseconds())})
	}
	if err := writeCSV(filepath.Join(dir, "preview-frames.csv"), []string{"run", "frame", "complete_ns", "render_ns", "missed", "skipped"}, rows); err != nil {
		return err
	}
	return writeCSV(filepath.Join(dir, "preview-cpu.csv"), []string{"run", "wall_ns", "cpu_ns"}, runs)
}

var samples = []int{0, 29, 30, 77, 78, 93, 107, 108, 143, 197, 198, 245, 269}

func exportEdit(dir, a, b string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "music.s16le"))
	if err != nil {
		return err
	}
	pcm := make([]int16, engine.ExportFrames*engine.SampleRate/engine.FPS)
	if len(raw) != 2*len(pcm) {
		return fmt.Errorf("unexpected background audio size: %d", len(raw))
	}
	if _, err := binary.Decode(raw, binary.LittleEndian, pcm); err != nil {
		return err
	}
	preview, err := engine.OpenEdit(a, b)
	if err != nil {
		return err
	}
	defer preview.Close()
	pixels := make([]byte, engine.FrameBytes)
	hashes := make(map[int][32]byte)
	for _, frame := range samples {
		if err := preview.Render(frame); err != nil {
			return err
		}
		if err := preview.Read(pixels); err != nil {
			return err
		}
		hashes[frame] = sha256.Sum256(pixels)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("preview-%03d.bgra", frame)), pixels, 0o644); err != nil {
			return err
		}
	}

	start := time.Now()
	edit, err := engine.OpenEdit(a, b)
	if err != nil {
		return err
	}
	defer edit.Close()
	e, err := engine.OpenExporter(filepath.Join(dir, "timeline.mp4"))
	if err != nil {
		return err
	}
	defer e.Close()
	var rows [][]string
	written := 0
	for frame := range engine.ExportFrames {
		if err := edit.Render(frame); err != nil {
			return err
		}
		if err := edit.Read(pixels); err != nil {
			return err
		}
		if err := e.Video(pixels); err != nil {
			return fmt.Errorf("encode video frame %d: %w", frame, err)
		}
		target := (frame + 1) * engine.SampleRate / engine.FPS
		for written < target && written < len(pcm) {
			end := min(written+e.AudioSize(), len(pcm))
			if err := e.Audio(pcm[written:end]); err != nil {
				return fmt.Errorf("encode audio sample %d: %w", written, err)
			}
			written = end
		}
		if slices.Contains(samples, frame) {
			check := sha256.Sum256(pixels)
			rows = append(rows, []string{fmt.Sprint(frame), fmt.Sprintf("%x", hashes[frame]), fmt.Sprintf("%x", check), fmt.Sprint(check == hashes[frame])})
		}
	}
	if err := e.Finish(); err != nil {
		return err
	}
	elapsed := time.Since(start)
	if err := writeCSV(filepath.Join(dir, "preencode.csv"),
		[]string{"frame", "preview_sha256", "preencode_sha256", "match"}, rows); err != nil {
		return err
	}
	data, err := json.MarshalIndent(map[string]any{
		"frames": engine.ExportFrames, "audio_samples": written, "duration_s": float64(engine.ExportFrames) / engine.FPS,
		"wall_ns": elapsed.Nanoseconds(), "samples": samples, "flash_frames": engine.FlashFrames,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "export.json"), append(data, '\n'), 0o644)
}

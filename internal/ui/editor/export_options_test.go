//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"
)

func TestExportReadbackFiles(t *testing.T) {
	dir := os.Getenv("YIJIAN_EXPORT_REPORT")
	if dir == "" {
		t.Skip("set YIJIAN_EXPORT_REPORT for the export acceptance samples")
	}
	_, source := phaseReport(t)
	h := edit.NewHistory(edit.New("中文导出"))
	if err := h.Import(source, 60); err != nil {
		t.Fatal(err)
	}
	if !h.ReplaceCaptions([]edit.Caption{{Start: 0, End: 30, Text: "OneCut · 导出读回"}}) {
		t.Fatal("could not add captions")
	}
	p := h.Project()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		name             string
		format           exportFormat
		short, fps, kbps int
		hevc             bool
	}{
		{"4k30-h264", exportMP4, 2160, 30, 35000, false},
		{"1080p60-hevc", exportMP4, 1080, 60, 14000, true},
		{"720p24", exportMOV, 720, 24, 7000, false},
		{"audio", exportM4A, 0, 0, 0, false},
		{"pcm", exportWAV, 0, 0, 0, false},
		{"captions", exportSRT, 0, 0, 0, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			o := exportOptions{Format: sample.format, Short: sample.short, FPS: sample.fps, Kbps: sample.kbps, HEVC: sample.hevc}
			if o.video() {
				s, err := o.settings(p.Ratio)
				if err != nil {
					t.Fatal(err)
				}
				encoder, err := engine.ProbeVideoEncoder(s)
				if err != nil && o.HEVC {
					t.Skip(videoEncoderError(true, err))
				}
				if err != nil {
					t.Fatal(err)
				}
				if o.HEVC && !strings.HasPrefix(encoder, "hevc_") || !o.HEVC && !strings.HasPrefix(encoder, "h264_") && encoder != "libopenh264" {
					t.Fatalf("unexpected encoder %s", encoder)
				}
				t.Logf("encoder=%s %dx%d @ %d fps target=%d bps", encoder, s.Width, s.Height, s.FPS, s.Bitrate)
			}
			path := filepath.Join(dir, fmt.Sprintf("%s.%s", sample.name, sample.format))
			start := time.Now()
			progress := 0.0
			err := exportWithOptions(context.Background(), p, path, o, func(next float64) {
				if next < progress || next > 1 {
					t.Fatalf("invalid progress %.3f after %.3f", next, progress)
				}
				progress = next
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("elapsed=%s bytes=%d estimated=%d", time.Since(start), info.Size(), o.estimatedBytes(p.Ratio, p.Length(), p.Captions))
		})
	}
}

func TestExportOptionValidation(t *testing.T) {
	options := defaultExportOptions()
	options.Short, options.FPS, options.Format = 480, 24, exportMOV
	settings, err := options.settings(edit.Wide)
	if err != nil || settings.Width != 852 || settings.Height != 480 || settings.FPS != 24 {
		t.Fatalf("settings = %+v, %v", settings, err)
	}
	options.Kbps = 6000
	if size := options.estimatedBytes(edit.Wide, 300, nil); size != 7_740_000 {
		t.Fatalf("10-second estimate = %d bytes", size)
	}
	options.FPS = 29
	if _, err := options.settings(edit.Wide); err == nil {
		t.Fatal("unsupported frame rate accepted")
	}
	options.FPS, options.Kbps = 60, -1
	if _, err := options.settings(edit.Wide); err == nil {
		t.Fatal("negative bitrate accepted")
	}
}

func TestSubtitleExportDoesNotOpenSourceMedia(t *testing.T) {
	p := edit.New("字幕")
	p.Captions = []edit.Caption{{Start: 0, End: 30, Text: "你好"}}
	path := filepath.Join(t.TempDir(), "中文字幕.srt")
	options := defaultExportOptions()
	options.Format = exportSRT
	if err := exportWithOptions(context.Background(), p, path, options, nil, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(srt(p.Captions)) {
		t.Fatalf("SRT = %q, %v", data, err)
	}
	if err := exportWithOptions(context.Background(), p, path, options, nil, nil); err == nil {
		t.Fatal("overwrote existing output")
	}
}

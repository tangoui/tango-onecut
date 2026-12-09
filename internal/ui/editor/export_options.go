//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"runtime"
	"slices"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

type exportFormat string

const (
	exportMP4 exportFormat = "mp4"
	exportMOV exportFormat = "mov"
	exportM4A exportFormat = "m4a"
	exportWAV exportFormat = "wav"
	exportSRT exportFormat = "srt"
)

const (
	minExportKbps = 100
	maxExportKbps = 240_000
)

var exportShortSides = []int{0, 480, 720, 1080, 1440, 2160}
var exportFrameRates = []int{24, 25, 30, 50, 60}

type exportOptions struct {
	Format             exportFormat
	Short, FPS, Kbps   int
	Quality            int
	HEVC, BurnCaptions bool
}

func defaultExportOptions() exportOptions {
	return exportOptions{Format: exportMP4, FPS: edit.FPS, BurnCaptions: true}
}

func (o exportOptions) video() bool { return o.Format == exportMP4 || o.Format == exportMOV }

func (o exportOptions) shortSide() int {
	if o.Short == 0 {
		return 1080
	}
	return o.Short
}

func (o exportOptions) settings(ratio edit.Ratio) (engine.ExportSettings, error) {
	s := engine.ExportSettings{Muxer: string(o.Format)}
	switch o.Format {
	case exportM4A:
		s.Muxer = "ipod"
		return s, nil
	case exportWAV, exportSRT:
		return s, nil
	case exportMP4, exportMOV:
	default:
		return s, apptext.Error("不支持此导出格式")
	}
	if !slices.Contains(exportShortSides, o.Short) || !slices.Contains(exportFrameRates, o.FPS) {
		return s, apptext.Error("不支持此导出分辨率或帧率")
	}
	if o.Quality < -1 || o.Quality > 1 || o.Kbps < 0 || o.Kbps > maxExportKbps || o.Kbps > 0 && o.Kbps < minExportKbps {
		return s, apptext.Error("导出码率无效")
	}
	s.Width, s.Height = exportDimensions(ratio, o.shortSide())
	s.FPS, s.HEVC = o.FPS, o.HEVC
	s.Bitrate = int64(o.Kbps) * 1000
	if s.Bitrate == 0 {
		s.Bitrate = 24_000_000 * int64(s.Width*s.Height) * int64(o.FPS) / (1920 * 1080 * edit.FPS)
		s.Bitrate = s.Bitrate * int64(4+o.Quality*2) / 4
		if o.HEVC {
			s.Bitrate = s.Bitrate * 2 / 3
		}
		s.Bitrate = min(s.Bitrate, maxExportKbps*1000)
	}
	return s, nil
}

func exportDimensions(ratio edit.Ratio, short int) (int, int) {
	w, h := ratio.Dimensions(short)
	return w &^ 1, h &^ 1
}

func (o exportOptions) estimatedBytes(ratio edit.Ratio, frames int, captions []edit.Caption) int64 {
	s, err := o.settings(ratio)
	if err != nil {
		return 0
	}
	switch o.Format {
	case exportSRT:
		return int64(len(srt(captions)))
	case exportWAV:
		return int64(frames)*frameSamples*4 + 80
	default:
		return (s.Bitrate + 192_000) * int64(frames) / (8 * edit.FPS)
	}
}

func videoEncoderError(hevc bool, err error) error {
	if !hevc {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return apptext.Errorf("VideoToolbox 无法以当前设置编码 HEVC：%w", err)
	case "windows":
		return apptext.Errorf("Media Foundation 无法以当前设置编码 HEVC，请检查系统 HEVC 扩展或硬件编码支持：%w", err)
	default:
		return apptext.Errorf("当前设备或 VA-API 驱动不支持 HEVC 编码：%w", err)
	}
}

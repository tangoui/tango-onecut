//go:build cgo && windows

package engine

import (
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

// Opening the export dialog probes codecs in the background. An export may
// start before that finishes, which crashed inside the Intel encoder driver.
func TestProbeOverlapsExport(t *testing.T) {
	settings := ExportSettings{Width: 1280, Height: 720, FPS: 30, Bitrate: 7_000_000, Muxer: "mp4"}
	if _, err := ProbeVideoEncoder(settings); err != nil {
		t.Skip(err)
	}
	hevc := ExportSettings{Width: 1920, Height: 1080, FPS: 30, Bitrate: 16_000_000, HEVC: true, Muxer: "mp4"}
	if _, err := ProbeVideoEncoder(hevc); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	var group sync.WaitGroup
	for worker := range 2 {
		group.Go(func() {
			for i := range 15 {
				if worker == 0 {
					if _, err := ProbeVideoEncoder(hevc); err != nil {
						t.Error(err)
					}
					continue
				}
				e, err := OpenConfiguredExporter(filepath.Join(dir, strconv.Itoa(i)+".mp4"), settings)
				if err != nil {
					t.Error(err)
					continue
				}
				e.Close()
			}
		})
	}
	group.Wait()
}

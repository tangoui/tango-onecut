//go:build cgo && (darwin || windows || (linux && !android))

package engine

import (
	"fmt"
	"os"
	"time"
)

var PreviewTiming = os.Getenv("YIJIAN_PREVIEW_TIMING") == "1"

func PreviewDuration(stage string, elapsed time.Duration) {
	if PreviewTiming {
		fmt.Fprintf(os.Stderr, "preview_timing %s %d\n", stage, elapsed.Nanoseconds())
	}
}

func PreviewTimer(stage string) func() {
	if !PreviewTiming {
		return func() {}
	}
	start := time.Now()
	return func() { PreviewDuration(stage, time.Since(start)) }
}

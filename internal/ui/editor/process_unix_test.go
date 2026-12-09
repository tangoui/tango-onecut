//go:build cgo && (darwin || (linux && !android))

package editor

import (
	"syscall"
	"testing"
)

func processCPU(t *testing.T) int64 {
	t.Helper()
	var stat syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &stat); err != nil {
		t.Fatal(err)
	}
	return stat.Utime.Nano() + stat.Stime.Nano()
}

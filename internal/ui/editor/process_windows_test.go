//go:build cgo

package editor

import (
	"testing"

	"golang.org/x/sys/windows"
)

func processCPU(t *testing.T) int64 {
	t.Helper()
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	duration := func(f windows.Filetime) int64 {
		return (int64(f.HighDateTime)<<32 + int64(f.LowDateTime)) * 100
	}
	return duration(kernel) + duration(user)
}

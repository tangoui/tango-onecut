//go:build cgo && (windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"strconv"
)

// Packaging pins the built engine and its size in the application binary.
var speechEngineSHA, speechEngineBytes string

func speechEngineSize() int64 {
	n, _ := strconv.ParseInt(speechEngineBytes, 10, 64)
	return n
}

func bundleContents() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

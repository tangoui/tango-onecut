//go:build cgo

package editor

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const speechEngineName = "whisper-cli.exe"

func offlineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + os.TempDir()}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

func speechArguments(ctx context.Context, weights modelFile, wav, prefix string) (string, string, string, error) {
	// The helper opens narrow paths. Give it only ASCII filenames relative
	// to the working directory, which CreateProcess receives as UTF-16.
	const name = "weights.bin"
	source, err := os.Open(weights.Path)
	if err != nil {
		return "", "", "", err
	}
	defer source.Close()
	weights.Path = filepath.Join(filepath.Dir(wav), name)
	target, err := os.OpenFile(weights.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", "", "", err
	}
	_, copyErr := io.Copy(target, io.LimitReader(source, weights.Bytes+1))
	if err := errors.Join(copyErr, target.Close()); err != nil {
		return "", "", "", err
	}
	if err := weights.verify(ctx); err != nil {
		return "", "", "", err
	}
	return name, filepath.Base(wav), filepath.Base(prefix), nil
}

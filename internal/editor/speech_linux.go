//go:build cgo && !android

package editor

import (
	"context"
	"os"
	"os/exec"
)

const speechEngineName = "whisper-cli"

func offlineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir(), "LANG=C.UTF-8"}
	return cmd
}

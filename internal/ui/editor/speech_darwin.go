//go:build cgo

package editor

import (
	"context"

	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"onecut/internal/core/apptext"
)

const speechEngineName = "whisper-cli"

// Release packaging may pin a rebuilt engine with -X; the defaults match the local candidate.
var (
	speechEngineSHA   = "6c5af632f96f09bd28438cd1ee276c032737b12d5e6f0df5e521a4bbe0977343"
	speechEngineBytes = "2219432"
)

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
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	if filepath.Base(macos) != "MacOS" || filepath.Base(contents) != "Contents" ||
		!strings.HasSuffix(filepath.Base(filepath.Dir(contents)), ".app") {
		return "", apptext.Error("字幕需要从可信应用包运行")
	}
	return contents, nil
}

func offlineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	prefix := []string{"-p", "(version 1) (allow default) (deny network*)", path}
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append(prefix, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir(), "LANG=en_US.UTF-8"}
	return cmd
}

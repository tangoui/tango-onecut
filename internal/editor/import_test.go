//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportRejectsDirectoryAndUnsupportedFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "folder.mp4")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "readme.txt")
	if err := os.WriteFile(bad, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, message string }{
		{dir, "是文件夹"},
		{bad, "不支持的文件格式"},
	} {
		_, _, err := probeVideo(tc.path)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v", tc.path, err)
		}
		_, err = probeMusic(tc.path)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v", tc.path, err)
		}
		_, err = probeDropped([]string{tc.path})
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
}

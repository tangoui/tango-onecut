//go:build cgo && (darwin || windows || (linux && !android))

package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tangoui/tango/service/paths"
)

func TestDraftStorageMigration(t *testing.T) {
	root := t.TempDir()
	home, config, data, cache := filepath.Join(root, "home"), filepath.Join(root, "config"), filepath.Join(root, "data"), filepath.Join(root, "cache")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", config)
	t.Setenv("LOCALAPPDATA", data)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CACHE_HOME", cache)
	switch runtime.GOOS {
	case "darwin":
		config = filepath.Join(home, "Library", "Application Support")
		data = config
		cache = filepath.Join(home, "Library", "Caches", "com.onecut.desktop")
	case "windows":
		cache = filepath.Join(data, "com.onecut.desktop", "Cache")
	case "linux":
		cache = filepath.Join(cache, "com.onecut.desktop")
	}
	config = filepath.Join(config, "local.yijian.dev")
	old, err := paths.For("local.yijian.dev")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path, want string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want {
			t.Fatalf("%s = %q, %v, want %q", path, b, err, want)
		}
	}
	const recent = `["old.yijian"]`
	write(filepath.Join(config, "recent-drafts.json"), recent)
	write(filepath.Join(old.Data, "state", "prefs.json"), "legacy data")
	write(filepath.Join(old.Cache, "model"), "legacy cache")
	want := filepath.Join(data, "com.onecut.desktop", "recent-drafts.json")
	if got := PrepareDraftStorage("com.onecut.desktop"); got != want {
		t.Fatalf("recent path = %q, want %q", got, want)
	}
	check(want, recent)
	check(filepath.Join(filepath.Dir(want), "state", "prefs.json"), "legacy data")
	check(filepath.Join(cache, "model"), "legacy cache")
	check(filepath.Join(config, "recent-drafts.json"), recent)
	check(filepath.Join(old.Cache, "model"), "legacy cache")

	write(want, "new state")
	PrepareDraftStorage("com.onecut.desktop")
	check(want, "new state")
	check(filepath.Join(config, "recent-drafts.json"), recent)
}

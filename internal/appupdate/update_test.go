package appupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func fixture(platform, arch string) metadata {
	suffix := map[string]string{"darwin": ".dmg", "linux": ".deb", "windows": ".zip"}[platform]
	name := "OneCut-v0.10.0-" + platform + "-" + arch + suffix
	digest := sha256.Sum256([]byte("example"))
	return metadata{Tag: "v0.10.0", Assets: []Asset{{Name: name, URL: downloadBase + "v0.10.0/" + name, Digest: "sha256:" + hex.EncodeToString(digest[:]), Size: 7}}}
}
func TestPlatformUpdates(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			m := fixture(platform, arch)
			r, e := selectRelease(m, "v0.9.2", platform, arch)
			if e != nil || r == nil {
				t.Fatalf("%s/%s: %v", platform, arch, e)
			}
			for _, current := range []string{"v0.10.0", "v1.0.0"} {
				if r, e = selectRelease(m, current, platform, arch); r != nil || e != nil {
					t.Fatalf("downgrade: %v %v", r, e)
				}
			}
		}
	}
}
func TestInvalidAssets(t *testing.T) {
	for _, mutate := range []func(*Asset){func(a *Asset) { a.Name = "../test.deb" }, func(a *Asset) { a.URL = "https://example.org/file" }, func(a *Asset) { a.Digest = "" }, func(a *Asset) { a.Size = sizeLimit + 1 }} {
		m := fixture("linux", "arm64")
		mutate(&m.Assets[0])
		if _, e := selectRelease(m, "v0.1.0", "linux", "arm64"); !errors.Is(e, ErrNoAsset) {
			t.Fatal(e)
		}
	}
}
func TestVerifiedDownload(t *testing.T) {
	m := fixture("linux", "arm64")
	r, _ := selectRelease(m, "v0.9.0", "linux", "arm64")
	for _, body := range []string{"exampl", "example!", "changed"} {
		dir := t.TempDir()
		if _, e := r.store(strings.NewReader(body), dir); e == nil {
			t.Fatal("accepted invalid content")
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatal("partial package left behind", err)
		}
	}
	dir := t.TempDir()
	p, e := r.store(strings.NewReader("example"), dir)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil || string(b) != "example" {
		t.Fatal(e)
	}
}
func TestLookupResponse(t *testing.T) {
	for _, tc := range []struct {
		status   int
		body     string
		expected error
	}{{404, "", ErrNoRelease}, {200, `{"tag_name":"v0.11.0","prerelease":true}`, ErrNoRelease}, {200, `{"tag_name":"v9.0.0","assets":[]}`, ErrNoAsset}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := check(context.Background(), s.URL)
		s.Close()
		if !errors.Is(err, tc.expected) {
			t.Fatalf("%v != %v", err, tc.expected)
		}
	}
}

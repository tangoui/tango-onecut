// Package appupdate checks official OneCut releases and stages verified installers.
package appupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/tangoui/tango/service/updater"
)

// Version is set from the release tag by the packaging workflow.
var Version = "v0.1.0-dev"

const api = "https://api.github.com/repos/tangoui/tango-onecut/releases/latest"
const downloadBase = "https://github.com/tangoui/tango-onecut/releases/download/"
const sizeLimit = 2 << 30

var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var ErrNoRelease = errors.New("no published stable release")
var ErrNoAsset = errors.New("no verified installer for this platform")

type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}
type Release struct {
	Tag   string
	Asset Asset
}
type metadata struct {
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
	Assets     []Asset
}

var client = &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" {
		return errors.New("invalid release redirect")
	}
	switch req.URL.Hostname() {
	case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return nil
	}
	return errors.New("unexpected release host")
}}

func request(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OneCut-Updater")
	return client.Do(req)
}
func Check(ctx context.Context) (*Release, error) { return check(ctx, api) }

func check(ctx context.Context, endpoint string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := request(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, ErrNoRelease
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub HTTP %d", res.StatusCode)
	}
	var m metadata
	raw, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 2<<20 {
		return nil, errors.New("release metadata exceeds size limit")
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return selectRelease(m, Version, runtime.GOOS, runtime.GOARCH)
}
func selectRelease(m metadata, current, platform, arch string) (*Release, error) {
	if m.Draft || m.Prerelease {
		return nil, ErrNoRelease
	}
	if !tagPattern.MatchString(m.Tag) {
		return nil, errors.New("invalid stable release tag")
	}
	cmp, err := updater.CompareVersions(m.Tag, current)
	if err != nil || cmp <= 0 {
		return nil, err
	}
	ext := map[string]string{"linux": "deb", "darwin": "dmg", "windows": "exe"}[platform]
	if ext == "" || (arch != "amd64" && arch != "arm64") {
		return nil, ErrNoAsset
	}
	name := fmt.Sprintf("OneCut-%s-%s-%s.%s", m.Tag, platform, arch, ext)
	for _, a := range m.Assets {
		if a.Name != name {
			continue
		}
		digest, err := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
		if a.URL != downloadBase+m.Tag+"/"+url.PathEscape(name) || !strings.HasPrefix(a.Digest, "sha256:") || err != nil || len(digest) != sha256.Size || a.Size <= 0 || a.Size > sizeLimit {
			return nil, ErrNoAsset
		}
		return &Release{Tag: m.Tag, Asset: a}, nil
	}
	return nil, ErrNoAsset
}
func (r *Release) Download(ctx context.Context) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	res, err := request(ctx, r.Asset.URL)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("GitHub HTTP %d", res.StatusCode)
	}
	return r.store(res.Body, filepath.Join(root, "OneCut", "updates"))
}
func (r *Release) store(body io.Reader, root string) (string, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "download-")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	f, err := os.CreateTemp(dir, ".part-")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, r.Asset.Size+1))
	if err = errors.Join(copyErr, f.Close()); err != nil {
		return "", err
	}
	if n != r.Asset.Size || !strings.EqualFold(r.Asset.Digest, "sha256:"+hex.EncodeToString(h.Sum(nil))) {
		return "", errors.New("installer checksum or size mismatch")
	}
	p := filepath.Join(dir, r.Asset.Name)
	if err = os.Rename(f.Name(), p); err != nil {
		return "", err
	}
	ok = true
	return p, nil
}

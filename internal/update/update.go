// Package update installs the latest stable GitHub release for the running application.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	repository   = "vinitkumar/github-pr-attention"
	latestURL    = "https://api.github.com/repos/" + repository + "/releases/latest"
	maxAssetSize = 256 << 20
)

// Release builds set version to the Git tag through the linker.
var version = "dev"

func Version() string { return version }

func Automatic() bool {
	return semver.IsValid(version) && os.Getenv("PR_ATTENTION_AUTO_UPDATE") != "0"
}

type Product int

const (
	CLI Product = iota
	Desktop
)

type installation struct {
	kind                 Product
	path, platform, arch string
}

type asset struct {
	Name   string
	Digest string
	Size   int64
}

// Upgrade returns the installed tag, or an empty string when already up to date.
func Upgrade(ctx context.Context, kind Product) (string, error) {
	if !semver.IsValid(version) {
		return "", errors.New("automatic upgrades require a release build")
	}
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	target := installation{kind: kind, platform: runtime.GOOS, arch: runtime.GOARCH}
	if target.platform != "darwin" && target.platform != "linux" || target.arch != "amd64" && target.arch != "arm64" {
		return "", errors.New("no release for this platform")
	}
	if kind == Desktop && target.platform == "linux" {
		path = os.Getenv("APPIMAGE")
		if !filepath.IsAbs(path) {
			return "", errors.New("launch the installed AppImage to update")
		}
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if kind == Desktop && target.platform == "darwin" {
		bundle := strings.TrimSuffix(path, "/Contents/MacOS/pr-attention-desktop")
		if bundle == path || !strings.HasSuffix(bundle, ".app") {
			return "", errors.New("launch the installed app bundle to update")
		}
		path = bundle
	}
	target.path = path
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return target.upgrade(ctx, http.DefaultClient, version)
}

func (i installation) assetName(tag string) string {
	if i.kind == CLI {
		osName := i.platform
		if osName == "darwin" {
			osName = "macos"
		}
		return fmt.Sprintf("pr-attention_%s_%s_%s.tar.gz", tag, osName, i.arch)
	}
	arch := i.arch
	if arch == "amd64" {
		arch = "x86_64"
	}
	if i.platform == "darwin" {
		return "PR-Attention-macOS-" + arch + ".zip"
	}
	if arch == "arm64" {
		arch = "aarch64"
	}
	return "PR-Attention-linux-" + arch + ".AppImage"
}

func get(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (i installation) upgrade(ctx context.Context, client *http.Client, current string) (string, error) {
	// Keep the original inode available to detect a concurrent installation.
	original, err := os.Open(i.path)
	if err != nil {
		return "", err
	}
	defer original.Close()
	body, err := get(ctx, client, latestURL)
	if err != nil {
		return "", err
	}
	defer body.Close()
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []asset
	}
	if err := json.NewDecoder(io.LimitReader(body, 2<<20)).Decode(&release); err != nil {
		return "", err
	}
	if !semver.IsValid(release.Tag) || release.Draft || release.Prerelease || semver.Prerelease(release.Tag) != "" {
		return "", errors.New("expected a stable release tag")
	}
	if semver.Compare(release.Tag, current) <= 0 {
		return "", nil
	}
	name := i.assetName(release.Tag)
	for _, a := range release.Assets {
		if a.Name != name {
			continue
		}
		dir, err := os.MkdirTemp(filepath.Dir(i.path), ".pr-attention-update-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "download")
		url := "https://github.com/" + repository + "/releases/download/" + release.Tag + "/" + name
		if err := a.download(ctx, client, url, path); err != nil {
			return "", err
		}
		staged, err := i.stage(ctx, path)
		if err != nil {
			return "", err
		}
		if err := replace(original, staged, i.path); err != nil {
			return "", err
		}
		return release.Tag, nil
	}
	return "", fmt.Errorf("release %s is missing %s", release.Tag, name)
}

func (a asset) download(ctx context.Context, client *http.Client, url, path string) error {
	if len(a.Digest) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(a.Digest, "sha256:") || a.Size <= 0 || a.Size > maxAssetSize {
		return errors.New("release asset has invalid digest or size")
	}
	body, err := get(ctx, client, url)
	if err != nil {
		return err
	}
	defer body.Close()
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, a.Size+1))
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if n != a.Size || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != a.Digest {
		return errors.New("release asset failed SHA-256 or size verification")
	}
	return closeErr
}

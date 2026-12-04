package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func archiveCLI(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	ar := tar.NewWriter(gz)
	body := []byte("new executable")
	if err := ar.WriteHeader(&tar.Header{Name: "pr-attention", Mode: 0755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := ar.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := ar.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallLatest(t *testing.T) {
	payload := archiveCLI(t)
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256(payload))
	for _, tc := range []struct {
		name, tag, digest                    string
		wantDownload, wantInstall, wantError bool
	}{
		{"upgrade", "v0.10.0", hash, true, true, false},
		{"current", "v0.9.0", hash, false, false, false},
		{"older", "v0.1.0", hash, false, false, false},
		{"bad digest", "v0.10.0", "sha256:" + strings.Repeat("0", 64), true, false, true},
		{"missing digest", "v0.10.0", "", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pr-attention")
			if err := os.WriteFile(path, []byte("original"), 0755); err != nil {
				t.Fatal(err)
			}
			name := "pr-attention_" + tc.tag + "_linux_amd64.tar.gz"
			downloaded := false
			client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				var data io.Reader
				switch r.URL.String() {
				case latestURL:
					data = strings.NewReader(fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"digest":%q,"size":%d}]}`, tc.tag, name, tc.digest, len(payload)))
				case "https://github.com/vinitkumar/github-pr-attention/releases/download/" + tc.tag + "/" + name:
					downloaded = true
					data = bytes.NewReader(payload)
				default:
					t.Fatalf("unexpected URL %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(data)}, nil
			})}
			target := installation{path: path, platform: "linux", arch: "amd64", kind: CLI}
			version, err := target.upgrade(context.Background(), client, "v0.9.0")
			if (err != nil) != tc.wantError || downloaded != tc.wantDownload || (version == tc.tag) != tc.wantInstall {
				t.Fatalf("version %q, downloaded %v, error %v", version, downloaded, err)
			}
			got, err := os.ReadFile(path)
			want := "original"
			if tc.wantInstall {
				want = "new executable"
			}
			if err != nil || string(got) != want {
				t.Fatalf("installed %q, error %v", got, err)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 {
				t.Fatalf("left staged files: %v, %v", entries, err)
			}
		})
	}
}

func TestDesktopAssets(t *testing.T) {
	for _, tc := range []struct{ platform, arch, name string }{
		{"darwin", "amd64", "PR-Attention-macOS-x86_64.zip"},
		{"darwin", "arm64", "PR-Attention-macOS-arm64.zip"},
		{"linux", "amd64", "PR-Attention-linux-x86_64.AppImage"},
		{"linux", "arm64", "PR-Attention-linux-aarch64.AppImage"},
	} {
		i := installation{kind: Desktop, platform: tc.platform, arch: tc.arch}
		if got := i.assetName("v0.2.0"); got != tc.name {
			t.Errorf("%s/%s: got %q, want %q", tc.platform, tc.arch, got, tc.name)
		}
	}
}

func TestAppImageUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Renamed.AppImage")
	if err := os.WriteFile(path, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	i := installation{kind: Desktop, platform: "linux", arch: "arm64", path: path}
	const payload = "AppImage release"
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		data := payload
		if r.URL.String() == latestURL {
			data = fmt.Sprintf(`{"tag_name":"v0.3.0","assets":[{"name":"PR-Attention-linux-aarch64.AppImage","size":%d,"digest":"sha256:%x"}]}`, len(payload), sha256.Sum256([]byte(payload)))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	if tag, err := i.upgrade(t.Context(), client, "v0.2.0"); err != nil || tag != "v0.3.0" {
		t.Fatalf("version %q, error %v", tag, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0100 == 0 {
		t.Fatalf("AppImage is not executable: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != payload {
		t.Fatalf("installed %q, error %v", got, err)
	}
}

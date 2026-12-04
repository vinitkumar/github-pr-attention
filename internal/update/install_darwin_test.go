package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSignedBundleUpdate(t *testing.T) {
	// Exercise the release workflow's archive format and bundle identifier.
	dir := t.TempDir()
	source := filepath.Join(dir, "PR Attention.app")
	exe := filepath.Join(source, "Contents/MacOS/pr-attention-desktop")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"/bin/cp", "/usr/bin/true", exe},
		{"/bin/cp", "../../desktop/Info.plist", filepath.Join(source, "Contents/Info.plist")},
		{"/usr/bin/codesign", "--force", "--sign", "-", source},
		{"/usr/bin/ditto", "-c", "-k", "--keepParent", source, filepath.Join(dir, "release.zip")},
	} {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", args[0], err, out)
		}
	}
	installed := filepath.Join(dir, "Installed.app")
	if err := os.Rename(source, installed); err != nil {
		t.Fatal(err)
	}
	original, err := os.Open(installed)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	target := installation{kind: Desktop, platform: "darwin", path: installed}
	staged, err := target.stage(t.Context(), filepath.Join(dir, "release.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := replace(original, staged, installed); err != nil {
		t.Fatal(err)
	}
	before, err := original.Stat()
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(installed)
	if err != nil || os.SameFile(before, after) {
		t.Fatalf("bundle was not replaced: %v", err)
	}
	if err := replace(original, staged, installed); err == nil {
		t.Fatal("a stale updater replaced the new bundle")
	}
}

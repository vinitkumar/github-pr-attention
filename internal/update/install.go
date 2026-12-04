package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func (i installation) stage(ctx context.Context, path string) (string, error) {
	if i.kind == CLI {
		return unpackCLI(path)
	}
	if i.platform == "linux" {
		return path, os.Chmod(path, 0755)
	}
	dir := filepath.Dir(path)
	if out, err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", path, dir).CombinedOutput(); err != nil {
		return "", fmt.Errorf("extract app: %w: %s", err, out)
	}
	bundle := filepath.Join(dir, "PR Attention.app")
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", "-R=identifier \"com.vinitkumar.pr-attention\"", bundle).CombinedOutput(); err != nil {
		return "", fmt.Errorf("verify app: %w: %s", err, out)
	}
	return bundle, nil
}

func unpackCLI(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	ar := tar.NewReader(gz)
	h, err := ar.Next()
	if err != nil {
		return "", err
	}
	if h.Name != "pr-attention" || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > maxAssetSize {
		return "", errors.New("invalid CLI release archive")
	}
	binary := filepath.Join(filepath.Dir(path), "pr-attention")
	out, err := os.OpenFile(binary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if err != nil {
		return "", err
	}
	_, err = io.CopyN(out, ar, h.Size)
	closeErr := out.Close()
	if err != nil {
		return "", err
	}
	return binary, closeErr
}

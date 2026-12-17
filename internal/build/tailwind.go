package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// TailwindLimit is the maximum number of bytes of a Tailwind CSS binary that
// are read from a download.
const TailwindLimit = 256 << 20

// Fetch downloads the Tailwind CSS binary for the given platform into the
// given directory and returns the path of the binary.
//
// The binary is downloaded from the releases of Tailwind CSS: the URL of the
// download is the base URL, the version and the name of the asset, joined by
// slashes. The download is read with the given context and the given client.
//
// The response must have the status 200 and its body must be at most
// TailwindLimit bytes long. The binary is written to the file tailwindcss in
// the given directory, with the mode 0700.
//
// The download is accepted only when the SHA-256 digest of the file is the
// digest of the asset in the specification: a file that is not the asset,
// however it came to be, is never used. A file that is not accepted is
// removed.
func (t *Tailwind) Fetch(ctx context.Context, client *http.Client, goos, goarch, dir string) (string, error) {
	name, err := t.Asset(goos, goarch)
	if err != nil {
		return "", err
	}

	url := t.BaseURL + "/" + t.Version + "/" + name

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("create the request for %s: %w", url, err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("get %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("get %s: %s", url, resp.Status)
	}

	path := filepath.Join(dir, "tailwindcss")
	sum, err := save(resp.Body, path)
	if err != nil {
		return "", err
	}

	want := t.SHA256[name]
	if sum != want {
		_ = os.Remove(path)
		return "", fmt.Errorf("%s: SHA-256 is %s, want %s", name, sum, want)
	}

	return path, nil
}

// Run builds the stylesheet of a product with the Tailwind CSS binary at the
// given path.
//
// The build runs in the directory src, which holds the clone of the repository
// of the product: the input and the output of the build are the paths of the
// specification, relative to src.
//
// The command is run with the given context. When the command fails, the
// returned error holds the command, the error of the command and the first
// bytes of its standard error.
func (t *Tailwind) Run(ctx context.Context, bin, src string) error {
	args := []string{
		"-i", t.Input,
		"-o", t.Output,
		"--minify",
	}

	return run(ctx, src, nil, bin, args...)
}

// save writes the body of a download of a Tailwind CSS binary into the file
// at the given path, with the mode 0700, and returns the SHA-256 digest of
// the body.
//
// The body is read with one byte more than the limit, so that a body that is
// longer than the limit is known to be longer than the limit. A file that
// cannot be written, or that is longer than the limit, is removed.
func save(body io.Reader, path string) (string, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", path, err)
	}

	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, TailwindLimit+1))
	if err != nil {
		file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("read %s: %w", path, err)
	}

	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("write %s: %w", path, err)
	}

	if err := os.Chmod(path, 0o700); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("chmod %s: %w", path, err)
	}

	if written > TailwindLimit {
		_ = os.Remove(path)
		return "", fmt.Errorf("%s: the download is larger than the limit of %d bytes", path, TailwindLimit)
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

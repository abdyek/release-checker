// Package fetch downloads the draft of a release with the GitHub CLI.
//
// The release information and the assets of a draft are fetched with the gh
// command, which holds the credentials of the caller: this package never
// handles a token itself.
//
// The draft is stored in a directory laid out as the draft package expects,
// so that it can be checked with verify.Draft: the release information is
// written to the release.json file and the assets are downloaded into the
// assets directory.
package fetch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// maxStderr is the maximum number of bytes of the standard error of a gh
// command that are reported in an error.
const maxStderr = 4096

// Fetcher downloads the draft of a release with the GitHub CLI.
type Fetcher struct {
	// GH is the path or the name of the gh command. Production uses "gh";
	// the tests use a fake script.
	GH string
}

// Draft downloads the draft release with the given tag of the given product
// into the directory dir.
//
// The directory is laid out as the draft package expects: the release
// information is written to the release.json file and the assets are
// downloaded into the assets directory.
//
// Only the files the product publishes for the tag are downloaded, and only
// when the release holds them as assets that are within the size limit of
// the product. Assets with other names are never downloaded.
//
// The command is run with the given context. When the gh command fails, the
// returned error holds the command, the error of the command and the first
// bytes of its standard error.
func (f Fetcher) Draft(ctx context.Context, p product.Product, tag, dir string) error {
	info, err := f.view(ctx, p, tag)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}

	path := filepath.Join(dir, draft.InfoFile)
	if err := os.WriteFile(path, info, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	release, err := draft.ReadInfo(dir)
	if err != nil {
		return err
	}

	assets := filepath.Join(dir, draft.AssetsDir)
	if err := os.MkdirAll(assets, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", assets, err)
	}

	names := wanted(p, tag, release)
	if len(names) == 0 {
		return nil
	}

	return f.download(ctx, p, tag, assets, names)
}

// view runs the gh command that reports the release information and returns
// its standard output, which is limited to the size allowed for the release
// information file.
func (f Fetcher) view(ctx context.Context, p product.Product, tag string) ([]byte, error) {
	args := []string{"release", "view", tag, "-R", p.Repo, "--json", "tagName,name,isDraft,assets"}

	cmd := exec.CommandContext(ctx, f.GH, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, f.failure(args, err, stderr.Bytes())
	}
	if err := cmd.Start(); err != nil {
		return nil, f.failure(args, err, stderr.Bytes())
	}

	data, readErr := draft.ReadLimited(stdout, draft.InfoFile, product.InfoLimit)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	// The rest of the output is dropped so that the command cannot block on a
	// full pipe while it is waited for.
	_, _ = io.Copy(io.Discard, stdout)

	if err := cmd.Wait(); err != nil {
		if readErr != nil {
			return nil, readErr
		}
		return nil, f.failure(args, err, stderr.Bytes())
	}
	if readErr != nil {
		return nil, readErr
	}
	return data, nil
}

// download runs the gh command that downloads the given assets of a release
// into the given directory.
func (f Fetcher) download(ctx context.Context, p product.Product, tag, dir string, names []string) error {
	args := []string{"release", "download", tag, "-R", p.Repo, "-D", dir}
	for _, name := range names {
		args = append(args, "-p", name)
	}

	cmd := exec.CommandContext(ctx, f.GH, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard

	if err := cmd.Run(); err != nil {
		return f.failure(args, err, stderr.Bytes())
	}
	return nil
}

// wanted returns the names of the files the product publishes for the tag
// that the release holds as assets that are within the size limit of the
// product. The names are returned in the order of the files of the product.
func wanted(p product.Product, tag string, release draft.Release) []string {
	sizes := map[string]int64{}
	for _, asset := range release.Assets {
		if _, ok := sizes[asset.Name]; !ok {
			sizes[asset.Name] = asset.Size
		}
	}

	names := []string{}
	for _, name := range p.Files(tag) {
		size, ok := sizes[name]
		if !ok {
			continue
		}
		if size > p.Limit(name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// failure returns the error of a gh command that failed.
func (f Fetcher) failure(args []string, err error, stderr []byte) error {
	return fmt.Errorf("%s: %w: %s", f.command(args), err, excerpt(stderr))
}

// command returns the command line of a gh command.
func (f Fetcher) command(args []string) string {
	return strings.TrimSpace(f.GH + " " + strings.Join(args, " "))
}

// excerpt returns the standard error of a gh command, trimmed and cut to the
// first bytes that are reported.
func excerpt(stderr []byte) string {
	if len(stderr) > maxStderr {
		stderr = stderr[:maxStderr]
	}
	return strings.TrimSpace(string(stderr))
}

// Package draft reads the on-disk representation of a draft GitHub release.
//
// A draft is a directory laid out as follows:
//
//	DIR/release.json  the output of
//	                  `gh release view TAG --json tagName,name,isDraft,assets`
//	DIR/assets/       the downloaded asset files
//
// Both the release information file and the asset files are untrusted input:
// they may be too large, they may not be regular files at all and the release
// information file may hold fields the checker does not know about. The
// helpers in this package therefore check the kind and the size of every file
// before its content is handed to the caller.
package draft

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/umono-cms/release-checker/internal/product"
)

// Names of the entries that make up a draft directory.
const (
	// InfoFile is the name of the file holding the release information of a
	// draft, the JSON document produced by the GitHub CLI.
	InfoFile = "release.json"
	// AssetsDir is the name of the directory holding the downloaded asset
	// files of a draft.
	AssetsDir = "assets"
)

// Release describes a release as reported by the GitHub CLI.
type Release struct {
	// TagName is the tag the release is published under.
	TagName string `json:"tagName"`
	// Name is the human readable title of the release.
	Name string `json:"name"`
	// IsDraft reports whether the release is still a draft.
	IsDraft bool `json:"isDraft"`
	// Assets are the assets attached to the release.
	Assets []Asset `json:"assets"`
}

// Asset describes a single asset attached to a release.
type Asset struct {
	// Name is the file name of the asset.
	Name string `json:"name"`
	// Size is the size of the asset in bytes.
	Size int64 `json:"size"`
	// Digest is the digest of the asset as reported by the GitHub CLI. It is
	// either empty, when the CLI does not report it, or of the form
	// "sha256:" followed by 64 hexadecimal digits.
	Digest string `json:"digest"`
}

// ErrTooLarge is returned when a file exceeds the size allowed for it.
var ErrTooLarge = errors.New("over the limit")

// ReadLimited reads at most limit bytes from r and returns them. The name is
// only used to describe the file in errors.
//
// When the reader holds more than limit bytes, ReadLimited returns an error
// that wraps ErrTooLarge and mentions the name and the limit; the data read so
// far is discarded and never returned.
func ReadLimited(r io.Reader, name string, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is over the limit of %d bytes: %w", name, limit, ErrTooLarge)
	}
	return data, nil
}

// ReadFile reads the file at path and returns its content. The name is only
// used to describe the file in errors.
//
// The path must refer to a regular file: a symbolic link, a directory or a
// device is rejected. The content is limited to limit bytes, as by ReadLimited.
func ReadFile(path, name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	defer f.Close()

	return ReadLimited(f, name, limit)
}

// ReadInfo reads the release information of the draft stored in dir and
// returns it. The release information file is limited to product.InfoLimit
// bytes and fields that are not known are ignored.
func ReadInfo(dir string) (Release, error) {
	data, err := ReadFile(filepath.Join(dir, InfoFile), InfoFile, product.InfoLimit)
	if err != nil {
		return Release{}, err
	}

	var release Release
	if err := json.Unmarshal(data, &release); err != nil {
		return Release{}, fmt.Errorf("parse %s: %w", InfoFile, err)
	}
	return release, nil
}

// ReadAsset reads the asset with the given name from the draft stored in dir
// and returns its content. The asset is limited to limit bytes.
func ReadAsset(dir, name string, limit int64) ([]byte, error) {
	return ReadFile(filepath.Join(dir, AssetsDir, name), name, limit)
}

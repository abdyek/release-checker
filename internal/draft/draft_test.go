package draft

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const sampleInfo = `{
  "tagName": "v0.11.0",
  "name": "umono v0.11.0",
  "isDraft": true,
  "assets": [
    {
      "name": "umono_v0.11.0_Linux_x86_64.tar.gz",
      "size": 12345,
      "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    },
    {
      "name": "checksums.txt",
      "size": 128,
      "digest": "sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
    }
  ],
  "unknownField": "ignored"
}`

func TestReadInfo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, InfoFile), []byte(sampleInfo), 0o644); err != nil {
		t.Fatalf("write %s: %v", InfoFile, err)
	}

	release, err := ReadInfo(dir)
	if err != nil {
		t.Fatalf("ReadInfo returned error: %v", err)
	}
	if release.TagName != "v0.11.0" {
		t.Errorf("TagName = %q, want %q", release.TagName, "v0.11.0")
	}
	if release.Name != "umono v0.11.0" {
		t.Errorf("Name = %q, want %q", release.Name, "umono v0.11.0")
	}
	if !release.IsDraft {
		t.Error("IsDraft = false, want true")
	}
	if len(release.Assets) != 2 {
		t.Fatalf("len(Assets) = %d, want 2", len(release.Assets))
	}
	if release.Assets[0].Name != "umono_v0.11.0_Linux_x86_64.tar.gz" {
		t.Errorf("Assets[0].Name = %q, want %q", release.Assets[0].Name, "umono_v0.11.0_Linux_x86_64.tar.gz")
	}
	if release.Assets[0].Size != 12345 {
		t.Errorf("Assets[0].Size = %d, want %d", release.Assets[0].Size, 12345)
	}
	if release.Assets[1].Name != "checksums.txt" {
		t.Errorf("Assets[1].Name = %q, want %q", release.Assets[1].Name, "checksums.txt")
	}
	if release.Assets[1].Digest != "sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210" {
		t.Errorf("Assets[1].Digest = %q, want the reported digest", release.Assets[1].Digest)
	}
}

func TestReadInfoMissing(t *testing.T) {
	dir := t.TempDir()

	_, err := ReadInfo(dir)
	if err == nil {
		t.Fatal("ReadInfo returned no error, want one")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadInfo error = %v, want it to satisfy errors.Is(err, fs.ErrNotExist)", err)
	}
	if !strings.Contains(err.Error(), InfoFile) {
		t.Errorf("ReadInfo error = %q, want it to mention %q", err, InfoFile)
	}
}

func TestReadLimited(t *testing.T) {
	const (
		name  = "checksums.txt"
		limit = 65536
	)

	t.Run("at limit", func(t *testing.T) {
		data := bytes.Repeat([]byte("a"), limit)

		got, err := ReadLimited(bytes.NewReader(data), name, limit)
		if err != nil {
			t.Fatalf("ReadLimited returned error: %v", err)
		}
		if !bytes.Equal(got, data) {
			t.Errorf("ReadLimited returned %d bytes, want %d", len(got), len(data))
		}
	})

	t.Run("over limit", func(t *testing.T) {
		data := bytes.Repeat([]byte("a"), limit+1)

		got, err := ReadLimited(bytes.NewReader(data), name, limit)
		if err == nil {
			t.Fatal("ReadLimited returned no error, want one")
		}
		if !errors.Is(err, ErrTooLarge) {
			t.Errorf("ReadLimited error = %v, want it to satisfy errors.Is(err, ErrTooLarge)", err)
		}
		if !strings.Contains(err.Error(), name) {
			t.Errorf("ReadLimited error = %q, want it to mention %q", err, name)
		}
		if !strings.Contains(err.Error(), strconv.FormatInt(limit, 10)) {
			t.Errorf("ReadLimited error = %q, want it to mention the limit %d", err, limit)
		}
		if got != nil {
			t.Errorf("ReadLimited returned %d bytes, want none", len(got))
		}
	})
}

func TestReadAsset(t *testing.T) {
	dir := t.TempDir()
	assets := filepath.Join(dir, AssetsDir)
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatalf("create %s: %v", AssetsDir, err)
	}
	content := []byte("asset content")
	if err := os.WriteFile(filepath.Join(assets, "asset.bin"), content, 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}

	got, err := ReadAsset(dir, "asset.bin", 1024)
	if err != nil {
		t.Fatalf("ReadAsset returned error: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("ReadAsset = %q, want %q", got, content)
	}
}

func TestReadAssetNotRegular(t *testing.T) {
	dir := t.TempDir()
	assets := filepath.Join(dir, AssetsDir)
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatalf("create %s: %v", AssetsDir, err)
	}

	target := filepath.Join(assets, "target.bin")
	if err := os.WriteFile(target, []byte("asset content"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Symlink(target, filepath.Join(assets, "link.bin")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if err := os.Mkdir(filepath.Join(assets, "subdir"), 0o755); err != nil {
		t.Fatalf("create directory: %v", err)
	}

	tests := []struct {
		name string
		file string
	}{
		{name: "symlink", file: "link.bin"},
		{name: "directory", file: "subdir"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := ReadAsset(dir, tt.file, 1024)
			if err == nil {
				t.Fatalf("ReadAsset returned %q, want an error", data)
			}
			if !strings.Contains(err.Error(), tt.file) {
				t.Errorf("ReadAsset error = %q, want it to mention %q", err, tt.file)
			}
		})
	}
}

func TestReadAssetMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, AssetsDir), 0o755); err != nil {
		t.Fatalf("create %s: %v", AssetsDir, err)
	}

	_, err := ReadAsset(dir, "missing.bin", 1024)
	if err == nil {
		t.Fatal("ReadAsset returned no error, want one")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadAsset error = %v, want it to satisfy errors.Is(err, fs.ErrNotExist)", err)
	}
}

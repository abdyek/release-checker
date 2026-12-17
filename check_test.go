package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/archive"
	"github.com/umono-cms/release-checker/internal/build"
	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// checkTag is the tag the drafts and the builds of the tests are made for.
const checkTag = "v0.11.0"

// checkManifest is the content of the manifest of the umono product at the
// tag v0.11.0.
var checkManifest = []byte(`{"version": "0.11.0"}`)

// checkEntry describes an entry of a release archive.
type checkEntry struct {
	// name is the name of the entry.
	name string
	// typeflag is the kind of the entry, such as tar.TypeReg.
	typeflag byte
	// mode holds the permission bits of the entry.
	mode int64
	// data holds the contents of a regular file.
	data []byte
	// linkname holds the target of a symbolic link.
	linkname string
}

// checkBaseEntries returns the entries of the archive with the given name, as
// they are at the tag v0.11.0.
//
// Every archive holds the same files, with the same permissions, but the
// binary it holds differs from one archive to the other.
func checkBaseEntries(name string) []checkEntry {
	return []checkEntry{
		{name: "umono", typeflag: tar.TypeReg, mode: 0o755, data: []byte("umono " + name)},
		{name: "README.md", typeflag: tar.TypeReg, mode: 0o644, data: []byte("# umono\n")},
		{name: "LICENSE", typeflag: tar.TypeReg, mode: 0o644, data: []byte("MIT\n")},
		{name: ".env.example", typeflag: tar.TypeReg, mode: 0o644, data: []byte("APP_URL=\n")},
		{name: product.ManifestFile, typeflag: tar.TypeReg, mode: 0o644, data: checkManifest},
	}
}

// checkArchive writes the given entries as a tar.gz archive and returns its
// content.
func checkArchive(entries []checkEntry) ([]byte, error) {
	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	for _, e := range entries {
		header := &tar.Header{
			Name:     e.name,
			Typeflag: e.typeflag,
			Mode:     e.mode,
			Size:     int64(len(e.data)),
			Linkname: e.linkname,
		}
		if e.typeflag != tar.TypeReg {
			header.Size = 0
		}

		if err := tw.WriteHeader(header); err != nil {
			return nil, err
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write(e.data); err != nil {
				return nil, err
			}
		}
	}

	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// checkChecksums returns the content of the checksums file of a release of
// the given product at the given tag: one line per checksummed file, made of
// its digest, two spaces and its name.
func checkChecksums(p product.Product, tag string, files map[string][]byte) []byte {
	lines := []string{}
	for _, name := range p.Checksummed(tag) {
		sum := sha256.Sum256(files[name])
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// checkDrafter writes a draft of a release of the umono product into the
// directory it is given.
//
// The draft holds every file of the release at the tag, the signature except.
type checkDrafter struct {
	// t is the test the fake belongs to.
	t *testing.T
	// change, when it is not nil, is called with the entries of the first
	// archive of the draft before they are written.
	change func(entries []checkEntry) []checkEntry
	// missing names the asset that is left out of the draft.
	missing string
	// called reports whether Draft was called.
	called bool
	// files holds the content of every file the fake wrote, by name.
	files map[string][]byte
}

// Draft writes a draft of the release of the given product at the given tag
// into the given directory.
func (f *checkDrafter) Draft(ctx context.Context, p product.Product, tag, dir string) error {
	f.called = true

	files := map[string][]byte{}

	for i, name := range p.Archives(tag) {
		if name == f.missing {
			continue
		}

		entries := checkBaseEntries(name)
		if i == 0 && f.change != nil {
			entries = f.change(entries)
		}

		data, err := checkArchive(entries)
		if err != nil {
			return err
		}
		files[name] = data
	}

	files[product.ManifestFile] = checkManifest
	files[product.ChecksumsFile] = checkChecksums(p, tag, files)

	names := []string{}
	for _, name := range p.Files(tag) {
		if name == product.SignatureFile {
			continue
		}
		if _, ok := files[name]; !ok {
			continue
		}
		names = append(names, name)
	}

	release := draft.Release{TagName: tag, Name: tag, IsDraft: true}
	for _, name := range names {
		release.Assets = append(release.Assets, draft.Asset{
			Name: name,
			Size: int64(len(files[name])),
		})
	}

	data, err := json.Marshal(release)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, draft.InfoFile), data, 0o644); err != nil {
		return err
	}

	assets := filepath.Join(dir, draft.AssetsDir)
	if err := os.MkdirAll(assets, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(assets, name), files[name], 0o644); err != nil {
			return err
		}
	}

	f.files = files

	return nil
}

// checkBuilder returns the files a build of the umono product holds.
type checkBuilder struct {
	// t is the test the fake belongs to.
	t *testing.T
	// err, when it is not nil, is the error the build fails with.
	err error
	// manifest, when it is not nil, is the content of the manifest the build
	// returns.
	manifest []byte
	// called reports whether Build was called.
	called bool
}

// Build returns the files the archives of the release must hold.
func (b *checkBuilder) Build(ctx context.Context, p product.Product, tag, dir string) (build.Result, error) {
	b.called = true

	if b.err != nil {
		return build.Result{}, b.err
	}

	archives := p.Archives(tag)

	result := build.Result{
		Archives: make([]map[string]archive.File, 0, len(archives)),
		Files:    map[string][]byte{},
	}

	for _, name := range archives {
		files := map[string]archive.File{}
		for _, e := range checkBaseEntries(name) {
			files[e.name] = archive.FileOf(e.data, os.FileMode(e.mode))
		}
		result.Archives = append(result.Archives, files)
	}

	manifest := checkManifest
	if b.manifest != nil {
		manifest = b.manifest
	}
	result.Files[product.ManifestFile] = manifest

	return result, nil
}

// checkReplace returns the entries with the entry of the given name replaced
// by the given one.
func checkReplace(entries []checkEntry, name string, e checkEntry) []checkEntry {
	for i, entry := range entries {
		if entry.name == name {
			entries[i] = e
			return entries
		}
	}
	return entries
}

// checkRemove returns the entries without the entry of the given name.
func checkRemove(entries []checkEntry, name string) []checkEntry {
	kept := make([]checkEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.name == name {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// checkChangeByte returns the entries with the first byte of the contents of
// the entry of the given name changed.
func checkChangeByte(entries []checkEntry, name string) []checkEntry {
	for i, entry := range entries {
		if entry.name != name {
			continue
		}
		data := make([]byte, len(entry.data))
		copy(data, entry.data)
		data[0] ^= 0xff
		entry.data = data
		entries[i] = entry
	}
	return entries
}

// checkOutDir returns a fresh directory that holds the checksums file of a
// check.
func checkOutDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "out")
}

// checkChecksumsAbsent checks that no checksums file was written in the given
// directory.
func checkChecksumsAbsent(t *testing.T, dir string) {
	t.Helper()

	checksums := filepath.Join(dir, product.ChecksumsFile)
	if _, err := os.Stat(checksums); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s exists, want it not to", checksums)
	}
}

// checkHasLine checks that the given text holds a line that starts with the
// given prefix.
func checkHasLine(text, prefix string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// TestRunCheckWritesTheChecksumsFile checks that the check command writes the
// checksums file of the draft when the inside of the archives of the draft is
// the inside of the build, and that it tells how to sign it.
func TestRunCheckWritesTheChecksumsFile(t *testing.T) {
	out := checkOutDir(t)

	f := &checkDrafter{t: t}
	b := &checkBuilder{t: t}

	var buf strings.Builder

	args := []string{"check", "-out", out, "umono", checkTag}
	if got := run(args, &buf, f, b); got != 0 {
		t.Errorf("run returned %d, want 0", got)
		t.Logf("output:\n%s", buf.String())
	}

	checksums := filepath.Join(out, product.ChecksumsFile)
	got, err := os.ReadFile(checksums)
	if err != nil {
		t.Fatalf("read %s: %v", checksums, err)
	}
	if want := f.files[product.ChecksumsFile]; !bytes.Equal(got, want) {
		t.Errorf("%s = %q, want %q", checksums, got, want)
	}

	abs, err := filepath.Abs(checksums)
	if err != nil {
		t.Fatalf("filepath.Abs returned error: %v", err)
	}

	text := buf.String()
	if !strings.Contains(text, "can be signed: umono@v0.11.0") {
		t.Errorf("output = %q, want it to contain %q", text, "can be signed: umono@v0.11.0")
	}

	want := "  minisign -S -m '" + abs + "' -t 'release umono@v0.11.0'"
	found := false
	for _, line := range strings.Split(text, "\n") {
		if line == want {
			found = true
		}
	}
	if !found {
		t.Errorf("output = %q, want a line %q", text, want)
	}
}

// TestRunCheckRejectsAChangedArchive checks that the check command fails when
// the inside of an archive of the draft is not the inside of the build and
// that it writes no checksums file.
func TestRunCheckRejectsAChangedArchive(t *testing.T) {
	first := "umono_" + checkTag + "_Linux_x86_64.tar.gz"

	tests := []struct {
		name   string
		change func(entries []checkEntry) []checkEntry
	}{
		{
			name: "changed byte",
			change: func(entries []checkEntry) []checkEntry {
				return checkChangeByte(entries, "umono")
			},
		},
		{
			name: "extra file",
			change: func(entries []checkEntry) []checkEntry {
				return append(entries, checkEntry{
					name:     "extra.txt",
					typeflag: tar.TypeReg,
					mode:     0o644,
					data:     []byte("extra\n"),
				})
			},
		},
		{
			name: "removed file",
			change: func(entries []checkEntry) []checkEntry {
				return checkRemove(entries, "LICENSE")
			},
		},
		{
			name: "symbolic link",
			change: func(entries []checkEntry) []checkEntry {
				return append(entries, checkEntry{
					name:     "link",
					typeflag: tar.TypeSymlink,
					mode:     0o777,
					linkname: "umono",
				})
			},
		},
		{
			name: "escaping entry",
			change: func(entries []checkEntry) []checkEntry {
				return append(entries, checkEntry{
					name:     "../escape",
					typeflag: tar.TypeReg,
					mode:     0o644,
					data:     []byte("escape\n"),
				})
			},
		},
		{
			name: "changed mode",
			change: func(entries []checkEntry) []checkEntry {
				return checkReplace(entries, "README.md", checkEntry{
					name:     "README.md",
					typeflag: tar.TypeReg,
					mode:     0o600,
					data:     []byte("# umono\n"),
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := checkOutDir(t)

			f := &checkDrafter{t: t, change: tt.change}
			b := &checkBuilder{t: t}

			var buf strings.Builder

			args := []string{"check", "-out", out, "umono", checkTag}
			if got := run(args, &buf, f, b); got != 1 {
				t.Errorf("run returned %d, want 1", got)
				t.Logf("output:\n%s", buf.String())
			}

			text := buf.String()
			if !checkHasLine(text, "FAIL  inside "+first) {
				t.Errorf("output = %q, want a line that starts with %q", text, "FAIL  inside "+first)
			}
			if !strings.Contains(text, "cannot be signed") {
				t.Errorf("output = %q, want it to contain %q", text, "cannot be signed")
			}

			checkChecksumsAbsent(t, out)
		})
	}
}

// TestRunCheckRejectsAManifestThatIsNotTheOneOfTheBuild checks that the
// check command fails when the manifest of the build is not the manifest of
// the draft and that it writes no checksums file.
func TestRunCheckRejectsAManifestThatIsNotTheOneOfTheBuild(t *testing.T) {
	out := checkOutDir(t)

	f := &checkDrafter{t: t}
	b := &checkBuilder{t: t, manifest: []byte(`{"version": "0.11.1"}`)}

	var buf strings.Builder

	args := []string{"check", "-out", out, "umono", checkTag}
	if got := run(args, &buf, f, b); got != 1 {
		t.Errorf("run returned %d, want 1", got)
		t.Logf("output:\n%s", buf.String())
	}

	text := buf.String()
	prefix := "FAIL  " + product.ManifestFile + " at the tag"
	if !checkHasLine(text, prefix) {
		t.Errorf("output = %q, want a line that starts with %q", text, prefix)
	}

	checkChecksumsAbsent(t, out)
}

// TestRunCheckDoesNotBuildAnIncompleteDraft checks that the check command
// fails without building anything when the draft misses a file of the release
// and that it writes no checksums file.
func TestRunCheckDoesNotBuildAnIncompleteDraft(t *testing.T) {
	out := checkOutDir(t)

	f := &checkDrafter{t: t, missing: "umono_" + checkTag + "_Linux_arm64.tar.gz"}
	b := &checkBuilder{t: t}

	var buf strings.Builder

	args := []string{"check", "-out", out, "umono", checkTag}
	if got := run(args, &buf, f, b); got != 1 {
		t.Errorf("run returned %d, want 1", got)
		t.Logf("output:\n%s", buf.String())
	}

	if b.called {
		t.Error("the builder was called, want it not to be")
	}

	checkChecksumsAbsent(t, out)
}

// TestRunCheckFailsWhenTheBuildFails checks that the check command fails with
// the code of a failed command when the build fails and that it writes no
// checksums file.
func TestRunCheckFailsWhenTheBuildFails(t *testing.T) {
	out := checkOutDir(t)

	f := &checkDrafter{t: t}
	b := &checkBuilder{t: t, err: errors.New("clone: no such file or directory")}

	var buf strings.Builder

	args := []string{"check", "-out", out, "umono", checkTag}
	if got := run(args, &buf, f, b); got != 2 {
		t.Errorf("run returned %d, want 2", got)
		t.Logf("output:\n%s", buf.String())
	}

	checkChecksumsAbsent(t, out)
}

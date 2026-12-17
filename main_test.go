package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/build"
	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
	"golang.org/x/crypto/blake2b"
)

// fakeDrafter records whether it was called and writes nothing.
type fakeDrafter struct {
	// called reports whether Draft was called.
	called bool
}

// Draft records the call and writes nothing.
func (f *fakeDrafter) Draft(ctx context.Context, p product.Product, tag, dir string) error {
	f.called = true
	return nil
}

// fakeBuilder records whether it was called and builds nothing.
type fakeBuilder struct {
	// called reports whether Build was called.
	called bool
}

// Build records the call and builds nothing.
func (b *fakeBuilder) Build(ctx context.Context, p product.Product, tag, dir string) (build.Result, error) {
	b.called = true
	return build.Result{}, nil
}

func TestRunUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no arguments", args: nil},
		{name: "unknown command", args: []string{"sign"}},
		{name: "missing tag", args: []string{"verify", "umono"}},
		{name: "unknown product", args: []string{"verify", "docs", "v0.11.0"}},
		{name: "invalid tag", args: []string{"verify", "umono", "v0.11"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeDrafter{}
			var out strings.Builder

			if got := run(tt.args, &out, f, nil); got != 2 {
				t.Errorf("run returned %d, want 2", got)
			}
			if f.called {
				t.Error("the drafter was called, want it not to be")
			}
		})
	}
}

// TestRunCheckRejectsABadCommandLine checks that the check command rejects a
// command line that names no tag or a tag that is not a version, without
// downloading or building anything.
func TestRunCheckRejectsABadCommandLine(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing tag", args: []string{"check", "umono"}},
		{name: "invalid tag", args: []string{"check", "umono", "v0.11"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeDrafter{}
			b := &fakeBuilder{}
			var out strings.Builder

			if got := run(tt.args, &out, f, b); got != 2 {
				t.Errorf("run returned %d, want 2", got)
			}
			if f.called {
				t.Error("the drafter was called, want it not to be")
			}
			if b.called {
				t.Error("the builder was called, want it not to be")
			}
		})
	}
}

// TestRunCheckWithAnExistingChecksumsFile checks that the check command
// refuses to check a release whose checksums file was already written and
// that it downloads nothing when it refuses.
func TestRunCheckWithAnExistingChecksumsFile(t *testing.T) {
	dir := t.TempDir()
	checksums := filepath.Join(dir, product.ChecksumsFile)
	if err := os.WriteFile(checksums, []byte("checksums\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", checksums, err)
	}

	f := &fakeDrafter{}
	b := &fakeBuilder{}
	var out strings.Builder

	args := []string{"check", "-out", dir, "umono", "v0.11.0"}
	if got := run(args, &out, f, b); got != 2 {
		t.Errorf("run returned %d, want 2", got)
	}
	if f.called {
		t.Error("the drafter was called, want it not to be")
	}
	if b.called {
		t.Error("the builder was called, want it not to be")
	}
}

func TestRunDownloadsTheDraft(t *testing.T) {
	f := &fakeDrafter{}
	var out strings.Builder

	if got := run([]string{"verify", "umono", "v0.11.0"}, &out, f, nil); got != 1 {
		t.Errorf("run returned %d, want 1", got)
	}
	if !f.called {
		t.Error("the drafter was not called, want it to be called")
	}
}

func TestRunWithDir(t *testing.T) {
	f := &fakeDrafter{}
	var out strings.Builder

	args := []string{"verify", "-dir", t.TempDir(), "umono", "v0.11.0"}
	if got := run(args, &out, f, nil); got != 1 {
		t.Errorf("run returned %d, want 1", got)
	}
	if f.called {
		t.Error("the drafter was called, want it not to be")
	}

	found := false
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasPrefix(line, "FAIL  release") {
			found = true
		}
	}
	if !found {
		t.Errorf("output = %q, want a line that starts with %q", out.String(), "FAIL  release")
	}
}

// TestRunRejectsATestKey checks that the command verifies a draft with the
// release key embedded in the trust package and never with a key made by a
// test.
func TestRunRejectsATestKey(t *testing.T) {
	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}

	tag := "v0.11.0"
	dir := t.TempDir()

	files := map[string][]byte{}
	for _, name := range p.Archives(tag) {
		files[name] = []byte("archive " + name)
	}
	files[product.ManifestFile] = []byte(`{"version": "0.11.0"}`)

	lines := []string{}
	for _, name := range p.Checksummed(tag) {
		sum := sha256.Sum256(files[name])
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	checksums := []byte(strings.Join(lines, "\n") + "\n")
	files[product.ChecksumsFile] = checksums
	files[product.SignatureFile] = testSignature(t, checksums, "release "+p.Ref(tag))

	writeDraft(t, dir, tag, files)

	f := &fakeDrafter{}
	var out strings.Builder

	if got := run([]string{"verify", "-dir", dir, "umono", tag}, &out, f, nil); got != 1 {
		t.Errorf("run returned %d, want 1", got)
	}
	if f.called {
		t.Error("the drafter was called, want it not to be")
	}

	text := out.String()
	if !strings.Contains(text, "ok    checksums.txt: 5 lines") {
		t.Errorf("output = %q, want it to contain %q", text, "ok    checksums.txt: 5 lines")
	}

	found := false
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if strings.HasPrefix(line, "FAIL  "+product.SignatureFile) && strings.Contains(line, "key id does not match") {
			found = true
		}
	}
	if !found {
		t.Errorf("output = %q, want a line that starts with %q and contains %q",
			text, "FAIL  "+product.SignatureFile, "key id does not match")
	}
}

// testKeyID is the id of the key the tests sign the drafts with. It is not
// the id of the release key embedded in the trust package.
var testKeyID = []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}

// testSignature returns the content of a minisign signature file of the given
// content, signed with a key made by the test and carrying the given trusted
// comment.
func testSignature(t *testing.T, content []byte, comment string) []byte {
	t.Helper()

	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey returned error: %v", err)
	}

	hash := blake2b.Sum512(content)
	signature := ed25519.Sign(private, hash[:])

	raw := make([]byte, 0, 2+len(testKeyID)+ed25519.SignatureSize)
	raw = append(raw, "ED"...)
	raw = append(raw, testKeyID...)
	raw = append(raw, signature...)

	message := make([]byte, 0, len(signature)+len(comment))
	message = append(message, signature...)
	message = append(message, comment...)
	global := ed25519.Sign(private, message)

	lines := []string{
		"untrusted comment: test",
		base64.StdEncoding.EncodeToString(raw),
		"trusted comment: " + comment,
		base64.StdEncoding.EncodeToString(global),
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// writeDraft writes the release information and the files of a draft of the
// release of the given tag into the given directory.
func writeDraft(t *testing.T, dir, tag string, files map[string][]byte) {
	t.Helper()

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	release := draft.Release{TagName: tag, Name: tag, IsDraft: true}
	for _, name := range names {
		release.Assets = append(release.Assets, draft.Asset{
			Name: name,
			Size: int64(len(files[name])),
		})
	}

	data, err := json.Marshal(release)
	if err != nil {
		t.Fatalf("marshal release: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, draft.InfoFile), data, 0o644); err != nil {
		t.Fatalf("write %s: %v", draft.InfoFile, err)
	}

	assetsDir := filepath.Join(dir, draft.AssetsDir)
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("create %s: %v", draft.AssetsDir, err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(assetsDir, name), files[name], 0o644); err != nil {
			t.Fatalf("write asset %s: %v", name, err)
		}
	}
}

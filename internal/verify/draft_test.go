package verify

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
	"github.com/umono-cms/trust"
	"golang.org/x/crypto/blake2b"
)

// draftKeyID is the id of the key the tests sign the drafts with.
var draftKeyID = []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}

// draftKeyPair is the ed25519 key pair the tests sign the drafts with.
var draftPublicKey, draftPrivateKey = draftKey()

// draftKey returns a new ed25519 key pair.
func draftKey() (ed25519.PublicKey, ed25519.PrivateKey) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(fmt.Sprintf("ed25519.GenerateKey returned error: %v", err))
	}
	return public, private
}

// draftProduct returns the product with the given name.
func draftProduct(t *testing.T, name string) product.Product {
	t.Helper()

	p, err := product.Lookup(name)
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}
	return p
}

// draftVerifier returns the verifier that checks the signatures the tests
// make with the test key.
func draftVerifier(t *testing.T) Verifier {
	t.Helper()

	public := make([]byte, 0, 2+len(draftKeyID)+ed25519.PublicKeySize)
	public = append(public, "Ed"...)
	public = append(public, draftKeyID...)
	public = append(public, draftPublicKey...)

	v, err := trust.NewReleaseVerifier(base64.StdEncoding.EncodeToString(public))
	if err != nil {
		t.Fatalf("trust.NewReleaseVerifier returned error: %v", err)
	}
	return v
}

// draftSignature returns the content of a minisign signature file of the
// given content, signed by the given key and carrying the given trusted
// comment.
func draftSignature(t *testing.T, key ed25519.PrivateKey, content []byte, comment string) []byte {
	t.Helper()

	hash := blake2b.Sum512(content)
	signature := ed25519.Sign(key, hash[:])

	raw := make([]byte, 0, 2+len(draftKeyID)+ed25519.SignatureSize)
	raw = append(raw, "ED"...)
	raw = append(raw, draftKeyID...)
	raw = append(raw, signature...)

	message := make([]byte, 0, len(signature)+len(comment))
	message = append(message, signature...)
	message = append(message, comment...)
	global := ed25519.Sign(key, message)

	lines := []string{
		"untrusted comment: test",
		base64.StdEncoding.EncodeToString(raw),
		"trusted comment: " + comment,
		base64.StdEncoding.EncodeToString(global),
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// draftRandom returns n random bytes.
func draftRandom(t *testing.T, n int) []byte {
	t.Helper()

	content := make([]byte, n)
	if _, err := rand.Read(content); err != nil {
		t.Fatalf("rand.Read returned error: %v", err)
	}
	return content
}

// draftConfig holds the changes a test makes to a draft.
type draftConfig struct {
	// content holds the new content of the files the test changes.
	content map[string][]byte
	// dropped holds the names of the files the test drops.
	dropped map[string]bool
	// key is the key the draft is signed with.
	key ed25519.PrivateKey
	// comment is the trusted comment of the signature.
	comment string
}

// draftOption changes the draft a test writes.
type draftOption func(*draftConfig)

// draftWithContent changes the content of the file with the given name.
func draftWithContent(name string, content []byte) draftOption {
	return func(c *draftConfig) {
		c.content[name] = content
	}
}

// draftWithout drops the file with the given name from the draft.
func draftWithout(name string) draftOption {
	return func(c *draftConfig) {
		c.dropped[name] = true
	}
}

// draftWithKey signs the draft with the given key.
func draftWithKey(key ed25519.PrivateKey) draftOption {
	return func(c *draftConfig) {
		c.key = key
	}
}

// draftWithComment signs the draft with the given trusted comment.
func draftWithComment(comment string) draftOption {
	return func(c *draftConfig) {
		c.comment = comment
	}
}

// draftWrite writes a complete and valid draft of a release of the given
// product and tag in a temporary directory and returns its path.
//
// The draft holds the release archives, the manifest of the products that
// publish one, the checksums file, the signature of the checksums file and
// the release information. The archives hold random bytes, the manifest
// holds the version of the tag, the checksums file lists every checksummed
// file and the signature is made with the test key.
//
// The options change the draft.
func draftWrite(t *testing.T, p product.Product, tag string, opts ...draftOption) string {
	t.Helper()

	config := &draftConfig{
		content: map[string][]byte{},
		dropped: map[string]bool{},
		key:     draftPrivateKey,
		comment: "release " + p.Ref(tag),
	}
	for _, opt := range opts {
		opt(config)
	}

	files := map[string][]byte{}
	for _, name := range p.Archives(tag) {
		files[name] = draftRandom(t, 64)
	}
	if p.HasManifest {
		files[product.ManifestFile] = []byte(`{"version": "` + strings.TrimPrefix(tag, "v") + `"}`)
	}
	for name, content := range config.content {
		if name == product.ChecksumsFile || name == product.SignatureFile {
			continue
		}
		files[name] = content
	}

	lines := []string{}
	for _, name := range p.Checksummed(tag) {
		content, ok := files[name]
		if !ok {
			continue
		}
		sum := sha256.Sum256(content)
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	checksums := []byte(strings.Join(lines, "\n") + "\n")
	if content, ok := config.content[product.ChecksumsFile]; ok {
		checksums = content
	}
	files[product.ChecksumsFile] = checksums

	files[product.SignatureFile] = draftSignature(t, config.key, checksums, config.comment)
	if content, ok := config.content[product.SignatureFile]; ok {
		files[product.SignatureFile] = content
	}

	for name := range config.dropped {
		delete(files, name)
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	rel := draft.Release{TagName: tag, Name: tag, IsDraft: true}
	for _, name := range names {
		content := files[name]
		sum := sha256.Sum256(content)
		rel.Assets = append(rel.Assets, draft.Asset{
			Name:   name,
			Size:   int64(len(content)),
			Digest: "sha256:" + hex.EncodeToString(sum[:]),
		})
	}

	dir := t.TempDir()
	draftWriteFiles(t, dir, rel, files)
	return dir
}

// draftWriteFiles writes a draft directory holding the given release
// information and files.
func draftWriteFiles(t *testing.T, dir string, rel draft.Release, files map[string][]byte) {
	t.Helper()

	data, err := json.Marshal(rel)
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
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(assetsDir, name), content, 0o644); err != nil {
			t.Fatalf("write asset %s: %v", name, err)
		}
	}
}

func TestDraftComplete(t *testing.T) {
	t.Run("umono", func(t *testing.T) {
		p := draftProduct(t, "umono")
		dir := draftWrite(t, p, "v0.11.0")

		report := Draft(p, "v0.11.0", dir, draftVerifier(t))
		if !report.OK() {
			t.Errorf("Draft returned %d failed results, want none", report.Failed())
			for _, res := range report.Results {
				t.Logf("%s", res)
			}
		}
		res := result(t, report, product.SignatureFile)
		if got, want := res.Note, "release umono@v0.11.0"; got != want {
			t.Errorf("note of %q = %q, want %q", product.SignatureFile, got, want)
		}
	})

	t.Run("cli", func(t *testing.T) {
		p := draftProduct(t, "cli")
		dir := draftWrite(t, p, "v0.6.0")

		report := Draft(p, "v0.6.0", dir, draftVerifier(t))
		if !report.OK() {
			t.Errorf("Draft returned %d failed results, want none", report.Failed())
			for _, res := range report.Results {
				t.Logf("%s", res)
			}
		}
	})
}

func TestDraftSignature(t *testing.T) {
	p := draftProduct(t, "umono")
	tag := "v0.11.0"

	t.Run("missing", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithout(product.SignatureFile))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.SignatureFile)
		checkProblem(t, res, "missing from the draft")
	})

	t.Run("another key", func(t *testing.T) {
		_, other := draftKey()
		dir := draftWrite(t, p, tag, draftWithKey(other))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.SignatureFile)
		checkProblem(t, res, "release signature: line 2: signature does not match the file")
	})

	t.Run("another version", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithComment("release umono@v0.11.1"))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.SignatureFile)
		checkProblem(t, res, `release signature: trusted comment must be "release umono@v0.11.0"`)
	})

	t.Run("another product", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithComment("release cli@v0.11.0"))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.SignatureFile)
		checkProblem(t, res, `release signature: trusted comment must be "release umono@v0.11.0"`)
	})

	t.Run("over the limit", func(t *testing.T) {
		size := int(product.SignatureLimit) + 1
		dir := draftWrite(t, p, tag, draftWithContent(product.SignatureFile, make([]byte, size)))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.SignatureFile)
		checkProblem(t, res, fmt.Sprintf("is %d bytes, over the limit of %d bytes", size, product.SignatureLimit))
	})
}

func TestDraftManifest(t *testing.T) {
	p := draftProduct(t, "umono")
	tag := "v0.11.0"

	t.Run("older version", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithContent(product.ManifestFile, []byte(`{"version": "0.10.0"}`)))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.ManifestFile)
		checkProblem(t, res, `version is "0.10.0", not "0.11.0"`)
	})

	t.Run("version with a v", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithContent(product.ManifestFile, []byte(`{"version": "v0.11.0"}`)))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.ManifestFile)
		checkProblem(t, res, `version is "v0.11.0", not "0.11.0"`)
	})

	t.Run("without version", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithContent(product.ManifestFile, []byte(`{}`)))

		report := Draft(p, tag, dir, draftVerifier(t))
		if report.OK() {
			t.Fatal("Draft returned no failed result, want one")
		}
		res := result(t, report, product.ManifestFile)
		checkProblem(t, res, "has no version")
	})
}

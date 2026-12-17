package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// acceptVerifier accepts every signature.
type acceptVerifier struct{}

// Verify accepts every signature.
func (acceptVerifier) Verify(checksums, sig []byte, ref string) error {
	return nil
}

// testTag is the tag of the releases used by the tests.
const testTag = "v0.11.0"

// testProduct returns the product used by the tests.
func testProduct(t *testing.T) product.Product {
	t.Helper()

	p, err := product.Lookup("cli")
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}
	return p
}

// digest returns the digest of the given content.
func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// release builds the release information of a draft of the given tag whose
// assets are the given names, with a size and a digest that match their
// content.
func release(tag string, names ...string) draft.Release {
	rel := draft.Release{TagName: tag, Name: tag, IsDraft: true}
	for _, name := range names {
		content := []byte(name)
		rel.Assets = append(rel.Assets, draft.Asset{
			Name:   name,
			Size:   int64(len(content)),
			Digest: digest(content),
		})
	}
	return rel
}

// assets returns the content of the assets with the given names.
func assets(names ...string) map[string][]byte {
	content := make(map[string][]byte, len(names))
	for _, name := range names {
		content[name] = []byte(name)
	}
	return content
}

// writeDraft writes a draft directory holding the given release information
// and assets.
func writeDraft(t *testing.T, dir string, rel draft.Release, content map[string][]byte) {
	t.Helper()

	data, err := json.Marshal(rel)
	if err != nil {
		t.Fatalf("marshal release: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, draft.InfoFile), data, 0o644); err != nil {
		t.Fatalf("write %s: %v", draft.InfoFile, err)
	}

	if len(content) == 0 {
		return
	}
	assetsDir := filepath.Join(dir, draft.AssetsDir)
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("create %s: %v", draft.AssetsDir, err)
	}
	for name, body := range content {
		if err := os.WriteFile(filepath.Join(assetsDir, name), body, 0o644); err != nil {
			t.Fatalf("write asset %s: %v", name, err)
		}
	}
}

// checksumsContent returns the content of a checksums file that lists the
// files the product checksums for the given tag with the digest of their
// content.
func checksumsContent(t *testing.T, p product.Product, tag string, content map[string][]byte) []byte {
	t.Helper()

	lines := []string{}
	for _, name := range p.Checksummed(tag) {
		sum := sha256.Sum256(content[name])
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+name)
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// result returns the result of the report for the given subject.
func result(t *testing.T, report Report, subject string) Result {
	t.Helper()

	for _, res := range report.Results {
		if res.Subject == subject {
			return res
		}
	}
	t.Fatalf("report has no result for %q", subject)
	return Result{}
}

// checkProblem fails the test when the result does not list the given problem.
func checkProblem(t *testing.T, res Result, problem string) {
	t.Helper()

	for _, got := range res.Problems {
		if got == problem {
			return
		}
	}
	t.Errorf("problems of %q = %q, want them to contain %q", res.Subject, strings.Join(res.Problems, "; "), problem)
}

func TestDraft(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	content := assets(files...)
	checksums := checksumsContent(t, p, testTag, content)
	content[product.ChecksumsFile] = checksums

	rel := release(testTag, files...)
	for i := range rel.Assets {
		if rel.Assets[i].Name == product.ChecksumsFile {
			rel.Assets[i].Size = int64(len(checksums))
			rel.Assets[i].Digest = digest(checksums)
		}
	}
	writeDraft(t, dir, rel, content)

	report := Draft(p, testTag, dir, acceptVerifier{})
	if !report.OK() {
		t.Errorf("Draft returned %d failed results, want none", report.Failed())
	}
	if got := len(report.Results); got != len(files)+1 {
		t.Errorf("Draft returned %d results, want %d", got, len(files)+1)
	}
	if got := result(t, report, "release").Note; got != "draft "+testTag {
		t.Errorf("note of the release = %q, want %q", got, "draft "+testTag)
	}
	for _, name := range files {
		if res := result(t, report, name); !res.OK() {
			t.Errorf("result of %q = %q, want it to pass", name, res)
		}
	}
}

func TestDraftNoVerifier(t *testing.T) {
	p := draftProduct(t, "umono")
	dir := draftWrite(t, p, "v0.11.0")

	report := Draft(p, "v0.11.0", dir, nil)
	res := result(t, report, product.SignatureFile)
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", product.SignatureFile, res)
	}
	checkProblem(t, res, "cannot be checked: no verifier")
}

func TestDraftRelease(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	t.Run("published", func(t *testing.T) {
		dir := t.TempDir()
		rel := release(testTag, files...)
		rel.IsDraft = false
		writeDraft(t, dir, rel, assets(files...))

		report := Draft(p, testTag, dir, acceptVerifier{})
		res := result(t, report, "release")
		if res.OK() {
			t.Fatalf("result of the release = %q, want it to fail", res)
		}
		checkProblem(t, res, "is published, not a draft")
	})

	t.Run("different tag", func(t *testing.T) {
		dir := t.TempDir()
		writeDraft(t, dir, release(testTag, files...), assets(files...))

		report := Draft(p, "v0.12.0", dir, acceptVerifier{})
		res := result(t, report, "release")
		if res.OK() {
			t.Fatalf("result of the release = %q, want it to fail", res)
		}
		checkProblem(t, res, `tag is "v0.11.0", not "v0.12.0"`)
	})

	t.Run("different name", func(t *testing.T) {
		dir := t.TempDir()
		rel := release(testTag, files...)
		rel.Name = "umono v0.11.0"
		writeDraft(t, dir, rel, assets(files...))

		report := Draft(p, testTag, dir, acceptVerifier{})
		res := result(t, report, "release")
		if res.OK() {
			t.Fatalf("result of the release = %q, want it to fail", res)
		}
		checkProblem(t, res, `name is "umono v0.11.0", not "v0.11.0"`)
	})
}

func TestDraftMissingFile(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	writeDraft(t, dir, release(testTag, files[:len(files)-1]...), assets(files[:len(files)-1]...))

	report := Draft(p, testTag, dir, acceptVerifier{})
	missing := files[len(files)-1]
	res := result(t, report, missing)
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", missing, res)
	}
	checkProblem(t, res, "missing from the draft")
}

func TestDraftExtraFile(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	names := append(append([]string{}, files...), "extra.txt")
	writeDraft(t, dir, release(testTag, names...), assets(names...))

	report := Draft(p, testTag, dir, acceptVerifier{})
	res := result(t, report, "extra.txt")
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", "extra.txt", res)
	}
	checkProblem(t, res, "not a file of the release")
}

func TestDraftOverLimit(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	rel := release(testTag, files...)
	for i := range rel.Assets {
		if rel.Assets[i].Name == product.ChecksumsFile {
			rel.Assets[i].Size = product.ChecksumsLimit + 1
		}
	}
	writeDraft(t, dir, rel, assets(files...))

	report := Draft(p, testTag, dir, acceptVerifier{})
	res := result(t, report, product.ChecksumsFile)
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", product.ChecksumsFile, res)
	}
	checkProblem(t, res, fmt.Sprintf("is %d bytes, over the limit of %d bytes", product.ChecksumsLimit+1, product.ChecksumsLimit))
}

func TestDraftDigestMismatch(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	rel := release(testTag, files...)
	for i := range rel.Assets {
		if rel.Assets[i].Name == product.ChecksumsFile {
			rel.Assets[i].Digest = "sha256:" + strings.Repeat("0", 64)
		}
	}
	writeDraft(t, dir, rel, assets(files...))

	report := Draft(p, testTag, dir, acceptVerifier{})
	res := result(t, report, product.ChecksumsFile)
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", product.ChecksumsFile, res)
	}
	checkProblem(t, res, "does not match the digest of the draft")
}

func TestDraftSizeMismatch(t *testing.T) {
	p := testProduct(t)
	files := p.Files(testTag)

	dir := t.TempDir()
	rel := release(testTag, files...)
	for i := range rel.Assets {
		if rel.Assets[i].Name == product.ChecksumsFile {
			rel.Assets[i].Size++
		}
	}
	writeDraft(t, dir, rel, assets(files...))

	report := Draft(p, testTag, dir, acceptVerifier{})
	res := result(t, report, product.ChecksumsFile)
	if res.OK() {
		t.Fatalf("result of %q = %q, want it to fail", product.ChecksumsFile, res)
	}
	checkProblem(t, res, "has 13 bytes, the draft says 14")
}

func TestDraftMissingInfo(t *testing.T) {
	p := testProduct(t)

	dir := t.TempDir()
	report := Draft(p, testTag, dir, acceptVerifier{})
	if report.OK() {
		t.Fatal("Draft returned no failed result, want one")
	}
	if got := len(report.Results); got != 1 {
		t.Fatalf("Draft returned %d results, want 1", got)
	}
	res := result(t, report, "release")
	if len(res.Problems) != 1 {
		t.Fatalf("problems of the release = %q, want one", strings.Join(res.Problems, "; "))
	}
	if !strings.Contains(res.Problems[0], draft.InfoFile) {
		t.Errorf("problem of the release = %q, want it to mention %q", res.Problems[0], draft.InfoFile)
	}
}

func TestResultString(t *testing.T) {
	tests := []struct {
		name   string
		result Result
		want   string
	}{
		{
			name:   "ok",
			result: Result{Subject: "release"},
			want:   "ok    release",
		},
		{
			name:   "ok with note",
			result: Result{Subject: "release", Note: "draft v0.11.0"},
			want:   "ok    release: draft v0.11.0",
		},
		{
			name:   "fail",
			result: Result{Subject: "release", Problems: []string{"first problem", "second problem"}},
			want:   "FAIL  release: first problem; second problem",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.result.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReport(t *testing.T) {
	report := Report{Results: []Result{
		{Subject: "release"},
		{Subject: "checksums.txt", Problems: []string{"missing from the draft"}},
		{Subject: "umono.json", Problems: []string{"missing from the draft"}},
	}}

	if report.OK() {
		t.Error("OK() = true, want false")
	}
	if got := report.Failed(); got != 2 {
		t.Errorf("Failed() = %d, want 2", got)
	}
}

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

// sumsTag is the tag of the releases used by the tests of this file.
const sumsTag = "v0.11.0"

// sumsProduct returns the product used by the tests of this file.
func sumsProduct(t *testing.T) product.Product {
	t.Helper()

	p, err := product.Lookup("cli")
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}
	return p
}

// sumsDigest returns the hexadecimal SHA-256 digest of the given content.
func sumsDigest(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

// sumsContent returns the content of the files with the given names, every
// file holding its own name.
func sumsContent(names ...string) map[string][]byte {
	content := make(map[string][]byte, len(names))
	for _, name := range names {
		content[name] = []byte(name)
	}
	return content
}

// sumsChecksums returns the content of a checksums file that lists the given
// files with the digest of their content.
func sumsChecksums(content map[string][]byte, names ...string) []byte {
	lines := []string{}
	for _, name := range names {
		lines = append(lines, sumsDigest(content[name])+"  "+name)
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// sumsWriteDraft writes a draft directory holding the given files with the
// given content.
func sumsWriteDraft(t *testing.T, dir string, names []string, content map[string][]byte) {
	t.Helper()

	rel := draft.Release{TagName: sumsTag, Name: sumsTag, IsDraft: true}
	for _, name := range names {
		body := content[name]
		rel.Assets = append(rel.Assets, draft.Asset{
			Name:   name,
			Size:   int64(len(body)),
			Digest: "sha256:" + sumsDigest(body),
		})
	}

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
	for name, body := range content {
		if err := os.WriteFile(filepath.Join(assetsDir, name), body, 0o644); err != nil {
			t.Fatalf("write asset %s: %v", name, err)
		}
	}
}

// sumsResult returns the result of the report for the given subject.
func sumsResult(t *testing.T, report Report, subject string) Result {
	t.Helper()

	for _, res := range report.Results {
		if res.Subject == subject {
			return res
		}
	}
	t.Fatalf("report has no result for %q", subject)
	return Result{}
}

// sumsCheckProblem fails the test when the result does not list the given
// problem.
func sumsCheckProblem(t *testing.T, res Result, problem string) {
	t.Helper()

	for _, got := range res.Problems {
		if got == problem {
			return
		}
	}
	t.Errorf("problems of %q = %q, want them to contain %q", res.Subject, strings.Join(res.Problems, "; "), problem)
}

func TestParseChecksums(t *testing.T) {
	const (
		first  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		second = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	)

	data := []byte(first + "  first.tar.gz\n" + second + "  second.tar.gz\n")

	sums, err := parseChecksums(data)
	if err != nil {
		t.Fatalf("parseChecksums returned error: %v", err)
	}
	if len(sums) != 2 {
		t.Fatalf("parseChecksums returned %d sums, want 2", len(sums))
	}
	if sums["first.tar.gz"] != first {
		t.Errorf("sum of first.tar.gz = %q, want %q", sums["first.tar.gz"], first)
	}
	if sums["second.tar.gz"] != second {
		t.Errorf("sum of second.tar.gz = %q, want %q", sums["second.tar.gz"], second)
	}
}

func TestParseChecksumsErrors(t *testing.T) {
	const sum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "empty",
			data: "",
			want: "is empty",
		},
		{
			name: "no newline",
			data: sum + "  file.tar.gz",
			want: "does not end with a newline",
		},
		{
			name: "not a checksum line",
			data: "hello\n",
			want: "line 1 is not a checksum line",
		},
		{
			name: "second line",
			data: sum + "  file.tar.gz\nhello\n",
			want: "line 2 is not a checksum line",
		},
		{
			name: "uppercase digest",
			data: strings.ToUpper(sum) + "  file.tar.gz\n",
			want: "line 1 is not a checksum line",
		},
		{
			name: "one space",
			data: sum + " file.tar.gz\n",
			want: "line 1 is not a checksum line",
		},
		{
			name: "two lines for the same file",
			data: sum + "  file.tar.gz\n" + sum + "  file.tar.gz\n",
			want: "has two lines for file.tar.gz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sums, err := parseChecksums([]byte(tt.data))
			if err == nil {
				t.Fatalf("parseChecksums returned %q, want an error", sums)
			}
			if err.Error() != tt.want {
				t.Errorf("parseChecksums error = %q, want %q", err.Error(), tt.want)
			}
		})
	}
}

func TestDraftChecksums(t *testing.T) {
	p := sumsProduct(t)
	files := p.Files(sumsTag)
	checksummed := p.Checksummed(sumsTag)

	t.Run("valid", func(t *testing.T) {
		content := sumsContent(files...)
		content[product.ChecksumsFile] = sumsChecksums(content, checksummed...)

		dir := t.TempDir()
		sumsWriteDraft(t, dir, files, content)

		report := Draft(p, sumsTag, dir, acceptVerifier{})
		if !report.OK() {
			t.Errorf("Draft returned %d failed results, want none", report.Failed())
		}

		res := sumsResult(t, report, product.ChecksumsFile)
		if res.Note != fmt.Sprintf("%d lines", len(checksummed)) {
			t.Errorf("note of %q = %q, want %q", res.Subject, res.Note, fmt.Sprintf("%d lines", len(checksummed)))
		}
		for _, name := range checksummed {
			res := sumsResult(t, report, name)
			want := "sha256 " + sumsDigest(content[name])
			if res.Note != want {
				t.Errorf("note of %q = %q, want %q", res.Subject, res.Note, want)
			}
		}
	})

	t.Run("missing line", func(t *testing.T) {
		content := sumsContent(files...)
		content[product.ChecksumsFile] = sumsChecksums(content, checksummed[:len(checksummed)-1]...)

		dir := t.TempDir()
		sumsWriteDraft(t, dir, files, content)

		report := Draft(p, sumsTag, dir, acceptVerifier{})

		missing := checksummed[len(checksummed)-1]
		res := sumsResult(t, report, product.ChecksumsFile)
		sumsCheckProblem(t, res, fmt.Sprintf("has no line for %s", missing))

		res = sumsResult(t, report, missing)
		sumsCheckProblem(t, res, "has no line in checksums.txt")
	})

	t.Run("extra line", func(t *testing.T) {
		content := sumsContent(files...)
		listed := append(append([]string{}, checksummed...), "extra.txt")
		content[product.ChecksumsFile] = sumsChecksums(content, listed...)

		dir := t.TempDir()
		sumsWriteDraft(t, dir, files, content)

		report := Draft(p, sumsTag, dir, acceptVerifier{})

		res := sumsResult(t, report, product.ChecksumsFile)
		sumsCheckProblem(t, res, "has a line for extra.txt, which is not a file of the release")
	})

	t.Run("line that does not match", func(t *testing.T) {
		content := sumsContent(files...)
		checksums := sumsChecksums(content, checksummed...)

		lines := strings.Split(strings.TrimSuffix(string(checksums), "\n"), "\n")
		lines[0] = sumsDigest([]byte("other content")) + "  " + checksummed[0]
		content[product.ChecksumsFile] = []byte(strings.Join(lines, "\n") + "\n")

		dir := t.TempDir()
		sumsWriteDraft(t, dir, files, content)

		report := Draft(p, sumsTag, dir, acceptVerifier{})

		res := sumsResult(t, report, checksummed[0])
		sumsCheckProblem(t, res, "does not match its line in checksums.txt")
	})
}

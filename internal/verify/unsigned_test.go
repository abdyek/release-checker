package verify

import (
	"bytes"
	"testing"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// unsignedHasResult reports whether the report holds a result for the given
// subject.
func unsignedHasResult(report Report, subject string) bool {
	for _, res := range report.Results {
		if res.Subject == subject {
			return true
		}
	}
	return false
}

func TestUnsigned(t *testing.T) {
	p := draftProduct(t, "umono")
	tag := "v0.11.0"

	t.Run("without signature", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithout(product.SignatureFile))

		report, _ := Unsigned(p, tag, dir)
		if !report.OK() {
			t.Errorf("Unsigned returned %d failed results, want none", report.Failed())
			for _, res := range report.Results {
				t.Logf("%s", res)
			}
		}
		if unsignedHasResult(report, product.SignatureFile) {
			t.Errorf("Unsigned returned a result for %q, want none", product.SignatureFile)
		}
	})

	t.Run("with signature", func(t *testing.T) {
		dir := draftWrite(t, p, tag)

		report, _ := Unsigned(p, tag, dir)
		if !report.OK() {
			t.Errorf("Unsigned returned %d failed results, want none", report.Failed())
			for _, res := range report.Results {
				t.Logf("%s", res)
			}
		}
		if unsignedHasResult(report, product.SignatureFile) {
			t.Errorf("Unsigned returned a result for %q, want none", product.SignatureFile)
		}
	})

	t.Run("missing archive", func(t *testing.T) {
		archive := p.Archives(tag)[0]
		dir := draftWrite(t, p, tag, draftWithout(archive))

		report, _ := Unsigned(p, tag, dir)
		if report.OK() {
			t.Fatal("Unsigned returned no failed result, want one")
		}
		res := result(t, report, archive)
		checkProblem(t, res, "missing from the draft")
	})

	t.Run("extra file", func(t *testing.T) {
		dir := draftWrite(t, p, tag, draftWithContent("extra.txt", []byte("extra")))

		report, _ := Unsigned(p, tag, dir)
		if report.OK() {
			t.Fatal("Unsigned returned no failed result, want one")
		}
		res := result(t, report, "extra.txt")
		checkProblem(t, res, "not a file of the release")
	})
}

func TestUnsignedContents(t *testing.T) {
	p := draftProduct(t, "umono")
	tag := "v0.11.0"

	dir := draftWrite(t, p, tag, draftWithout(product.SignatureFile))

	report, contents := Unsigned(p, tag, dir)
	if !report.OK() {
		t.Errorf("Unsigned returned %d failed results, want none", report.Failed())
		for _, res := range report.Results {
			t.Logf("%s", res)
		}
	}

	names := append(p.Archives(tag), product.ChecksumsFile)
	for _, name := range names {
		got, ok := contents[name]
		if !ok {
			t.Errorf("Unsigned returned no content for %q", name)
			continue
		}
		want, err := draft.ReadAsset(dir, name, p.Limit(name))
		if err != nil {
			t.Fatalf("draft.ReadAsset returned error: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("content of %q = %q, want %q", name, got, want)
		}
	}

	if _, ok := contents[product.SignatureFile]; ok {
		t.Errorf("Unsigned returned the content of %q, want none", product.SignatureFile)
	}
}

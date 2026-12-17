// Package verify checks the draft of a release against the expectations of a
// product.
//
// A check produces a report made of results, one per checked subject: the
// release itself and every file that belongs to it. Every result either
// passes or lists the problems that were found. The draft of a release is
// checked with Draft, which looks at the release information and at the
// assets that were downloaded along with it. A draft that is not signed yet
// is checked with Unsigned, which leaves the signature out.
package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// Verifier checks the signature of a checksums file.
//
// Verify reports whether sig is the signature of checksums for the release
// identified by ref, which is the human readable reference of a release, in
// the "name@tag" form. The release verifier of github.com/umono-cms/trust
// satisfies this interface.
type Verifier interface {
	// Verify checks the signature of the checksums file.
	Verify(checksums, sig []byte, ref string) error
}

// Result is the outcome of the check of a single subject.
type Result struct {
	// Subject is the name of the file that was checked or "release" when the
	// release itself was checked.
	Subject string
	// Note is the remark that describes a subject that passed.
	Note string
	// Problems lists the problems that were found in the subject.
	Problems []string
}

// OK reports whether the subject passed the check, that is whether no problem
// was found.
func (r Result) OK() bool {
	return len(r.Problems) == 0
}

// String returns a one line description of the result. A subject that passed
// is reported as "ok" followed by its name and, when there is one, its note.
// A subject that failed is reported as "FAIL" followed by its name and by its
// problems.
func (r Result) String() string {
	if r.OK() {
		if r.Note != "" {
			return "ok    " + r.Subject + ": " + r.Note
		}
		return "ok    " + r.Subject
	}
	return "FAIL  " + r.Subject + ": " + strings.Join(r.Problems, "; ")
}

// Report is the outcome of the check of a release. It holds one result per
// checked subject.
type Report struct {
	// Results holds the result of every checked subject.
	Results []Result
}

// OK reports whether every checked subject passed the check.
func (r Report) OK() bool {
	for _, result := range r.Results {
		if !result.OK() {
			return false
		}
	}
	return true
}

// Failed returns the number of checked subjects that did not pass the check.
func (r Report) Failed() int {
	failed := 0
	for _, result := range r.Results {
		if !result.OK() {
			failed++
		}
	}
	return failed
}

// Draft checks the draft of a release of the given product, stored in dir,
// against the files the product publishes for the given tag.
//
// The draft must be laid out as described by the draft package: the release
// information in the release.json file and the asset files in the assets
// directory. When the release information cannot be read, the report holds a
// single failed result that describes the error.
//
// The report holds the result of the release itself, the result of every file
// the product publishes for the tag and the result of every asset of the
// draft that does not belong to the release.
//
// The checksums file is checked against the files it lists: the report lists
// the files that have no line in the checksums file, the lines that have no
// file and the files whose content does not match their line.
//
// The manifest of the products that publish one is checked against the
// version of the tag.
//
// The signature of the checksums file is checked with the verifier. When no
// verifier was given, the result of the signature file lists that the
// signature cannot be checked.
func Draft(p product.Product, tag, dir string, v Verifier) Report {
	report, _ := inspect(p, tag, dir, true, v)
	return report
}

// Unsigned checks the draft of a release of the given product, stored in dir,
// against the files the product publishes for the given tag.
//
// It makes every check of Draft except the signature, for the check command
// before signing: a signature that is already in the draft is neither
// required nor read.
//
// The returned map holds the content of every file that was read and is meant
// to be used only when the report is OK.
func Unsigned(p product.Product, tag, dir string) (Report, map[string][]byte) {
	return inspect(p, tag, dir, false, nil)
}

// inspect checks the draft of a release of the given product, stored in dir,
// against the files the product publishes for the given tag.
//
// When signed is false, the signature of the checksums file is not expected:
// the report holds no result for it and the file is not read.
//
// The returned map holds the content of every file that was read. It is nil
// when the release information cannot be read.
func inspect(p product.Product, tag, dir string, signed bool, v Verifier) (Report, map[string][]byte) {
	info, err := draft.ReadInfo(dir)
	if err != nil {
		return Report{
			Results: []Result{
				{
					Subject:  "release",
					Problems: []string{err.Error()},
				},
			},
		}, nil
	}

	results := []*Result{}
	bySubject := map[string]*Result{}

	release := &Result{Subject: "release"}
	results = append(results, release)
	bySubject[release.Subject] = release

	if !info.IsDraft {
		release.Problems = append(release.Problems, "is published, not a draft")
	}
	if info.TagName != tag {
		release.Problems = append(release.Problems, fmt.Sprintf("tag is %q, not %q", info.TagName, tag))
	}
	if info.Name != tag {
		release.Problems = append(release.Problems, fmt.Sprintf("name is %q, not %q", info.Name, tag))
	}
	if release.OK() {
		release.Note = "draft " + tag
	}

	assets := map[string]draft.Asset{}
	for _, asset := range info.Assets {
		if _, ok := assets[asset.Name]; !ok {
			assets[asset.Name] = asset
		}
	}

	expected := p.Files(tag)
	files := expected
	if !signed {
		files = make([]string, 0, len(expected))
		for _, name := range expected {
			if name == product.SignatureFile {
				continue
			}
			files = append(files, name)
		}
	}

	for _, name := range files {
		result := &Result{Subject: name}
		results = append(results, result)
		bySubject[name] = result
	}

	contents := map[string][]byte{}
	for _, name := range files {
		result := bySubject[name]

		asset, ok := assets[name]
		if !ok {
			result.Problems = append(result.Problems, "missing from the draft")
			continue
		}

		limit := p.Limit(name)
		if asset.Size > limit {
			result.Problems = append(result.Problems, fmt.Sprintf("is %d bytes, over the limit of %d bytes", asset.Size, limit))
			continue
		}

		data, err := draft.ReadAsset(dir, name, limit)
		if err != nil {
			result.Problems = append(result.Problems, err.Error())
			continue
		}
		contents[name] = data

		if int64(len(data)) != asset.Size {
			result.Problems = append(result.Problems, fmt.Sprintf("has %d bytes, the draft says %d", len(data), asset.Size))
			continue
		}

		if asset.Digest != "" {
			sum := sha256.Sum256(data)
			if asset.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
				result.Problems = append(result.Problems, "does not match the digest of the draft")
			}
		}
	}

	checkChecksums(p, tag, contents, bySubject)
	checkManifest(p, tag, contents, bySubject)
	if signed {
		checkSignature(p, tag, contents, bySubject, v)
	}

	released := map[string]bool{}
	for _, name := range expected {
		released[name] = true
	}

	extra := []string{}
	for _, asset := range info.Assets {
		if !released[asset.Name] {
			extra = append(extra, asset.Name)
		}
	}
	sort.Strings(extra)

	for _, name := range extra {
		result := &Result{Subject: name, Problems: []string{"not a file of the release"}}
		results = append(results, result)
		bySubject[name] = result
	}

	report := Report{Results: make([]Result, 0, len(results))}
	for _, result := range results {
		report.Results = append(report.Results, *result)
	}
	return report, contents
}

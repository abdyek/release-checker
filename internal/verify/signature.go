package verify

import (
	"github.com/umono-cms/release-checker/internal/product"
)

// checkSignature checks the signature of the checksums file of a release.
//
// The contents map holds the content of every file of the release that was
// read and the bySubject map holds the result of every file of the release.
//
// The signature is only checked when both the signature and the checksums
// file were read and when a verifier was given. When no verifier was given,
// the result of the signature file lists that the signature cannot be
// checked.
func checkSignature(p product.Product, tag string, contents map[string][]byte, bySubject map[string]*Result, v Verifier) {
	result := bySubject[product.SignatureFile]
	if result == nil {
		return
	}

	sig, ok := contents[product.SignatureFile]
	if !ok {
		return
	}

	checksums, ok := contents[product.ChecksumsFile]
	if !ok {
		result.Problems = append(result.Problems, "cannot be checked: checksums.txt is missing")
		return
	}

	if v == nil {
		result.Problems = append(result.Problems, "cannot be checked: no verifier")
		return
	}

	ref := p.Ref(tag)
	if err := v.Verify(checksums, sig, ref); err != nil {
		result.Problems = append(result.Problems, err.Error())
		return
	}

	result.Note = "release " + ref
}

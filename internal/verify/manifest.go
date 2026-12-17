package verify

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/umono-cms/release-checker/internal/product"
)

// checkManifest checks the manifest of a release against the version of the
// tag the release is published under.
//
// The contents map holds the content of every file of the release that was
// read and the bySubject map holds the result of every file of the release.
//
// The manifest is only checked for the products that publish one and when its
// content was read.
func checkManifest(p product.Product, tag string, contents map[string][]byte, bySubject map[string]*Result) {
	if !p.HasManifest {
		return
	}

	result := bySubject[product.ManifestFile]
	if result == nil {
		return
	}

	data, ok := contents[product.ManifestFile]
	if !ok {
		return
	}

	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		result.Problems = append(result.Problems, fmt.Sprintf("is not valid JSON: %v", err))
		return
	}

	value, ok := manifest["version"]
	if !ok {
		result.Problems = append(result.Problems, "has no version")
		return
	}

	version, ok := value.(string)
	if !ok {
		result.Problems = append(result.Problems, "version is not a string")
		return
	}

	want := strings.TrimPrefix(tag, "v")
	if version != want {
		result.Problems = append(result.Problems, fmt.Sprintf("version is %q, not %q", version, want))
		return
	}

	if result.OK() {
		result.Note = "sha256 " + hexDigest(data)
	}
}

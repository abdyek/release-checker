// Package product describes the release artifacts that are published for the
// umono project and its companion command line tool.
//
// Each product owns a set of release assets (archives, a manifest, a checksum
// file and a signature file) that a release checker is expected to download
// and verify. The helpers in this package compute the asset names for a given
// release tag, the maximum size allowed for each kind of asset and the
// human readable reference used to identify a release.
package product

import (
	"fmt"
	"regexp"
)

// Names of the files published alongside the release archives.
const (
	// ChecksumsFile is the name of the file listing the checksums of every
	// released archive.
	ChecksumsFile = "checksums.txt"
	// SignatureFile is the name of the minisign signature of ChecksumsFile.
	SignatureFile = "checksums.txt.minisig"
	// ManifestFile is the name of the manifest describing a release.
	ManifestFile = "umono.json"
)

// Maximum size, in bytes, that a downloaded asset is allowed to have.
const (
	// SignatureLimit is the maximum size of the signature file.
	SignatureLimit = 4 << 10
	// ChecksumsLimit is the maximum size of the checksums file.
	ChecksumsLimit = 64 << 10
	// InfoLimit is the maximum size of a release information file.
	InfoLimit = 1 << 20
	// ManifestLimit is the maximum size of the manifest file.
	ManifestLimit = 1 << 20
	// ArchiveLimit is the maximum size of a release archive.
	ArchiveLimit = 100 << 20
)

// Product describes a single published product and the artifacts released for
// it. Use Lookup to obtain a Product by name.
type Product struct {
	// Name is the short identifier of the product, either "umono" or "cli".
	Name string
	// Repo is the GitHub repository that hosts the product, in the
	// "owner/name" form.
	Repo string
	// HasManifest reports whether the product publishes a manifest file.
	HasManifest bool

	// archive builds the release archive names for a tag.
	archive func(version string) []string
}

// Lookup returns the product with the given name. The name must be either
// "umono" or "cli"; any other name yields an error naming the unknown
// product and listing the supported ones.
func Lookup(name string) (Product, error) {
	switch name {
	case "umono":
		return Product{
			Name:        "umono",
			Repo:        "umono-cms/umono",
			HasManifest: true,
			archive:     umonoArchives,
		}, nil
	case "cli":
		return Product{
			Name:        "cli",
			Repo:        "umono-cms/cli",
			HasManifest: false,
			archive:     cliArchives,
		}, nil
	default:
		return Product{}, fmt.Errorf("unknown product %q: supported products are umono and cli", name)
	}
}

// Archives returns the names of the release archives published for the given
// tag, ordered by target platform: linux amd64, linux arm64, darwin amd64 and
// darwin arm64.
func (p Product) Archives(tag string) []string {
	if p.archive == nil {
		return nil
	}
	return p.archive(tag)
}

// Checksummed returns the names of the artifacts whose checksums are listed in
// the checksums file: the release archives followed by the manifest, if the
// product publishes one.
func (p Product) Checksummed(tag string) []string {
	files := p.Archives(tag)
	if p.HasManifest {
		files = append(files, ManifestFile)
	}
	return files
}

// Files returns the names of every file that belongs to a release: the
// checksummed artifacts, the checksums file and the signature file.
func (p Product) Files(tag string) []string {
	files := p.Checksummed(tag)
	files = append(files, ChecksumsFile, SignatureFile)
	return files
}

// Limit returns the maximum size, in bytes, allowed for a file with the given
// name. Unknown names are treated as release archives.
func (p Product) Limit(name string) int64 {
	switch name {
	case SignatureFile:
		return SignatureLimit
	case ChecksumsFile:
		return ChecksumsLimit
	case ManifestFile:
		return ManifestLimit
	default:
		return ArchiveLimit
	}
}

// Ref returns the human readable reference of a release of the product, in
// the "name@tag" form, for example "umono@v0.11.0".
func (p Product) Ref(tag string) string {
	return p.Name + "@" + tag
}

// tagPattern matches a release tag of the form vMAJOR.MINOR.PATCH where every
// number is decimal and free of leading zeros.
var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ValidTag reports whether the given tag is a valid release tag, that is a
// vMAJOR.MINOR.PATCH version whose numbers are decimal and carry no leading
// zeros. Pre-release and build metadata suffixes are not valid.
func ValidTag(tag string) bool {
	return tagPattern.MatchString(tag)
}

// umonoArchives returns the release archive names published for the umono
// product.
func umonoArchives(tag string) []string {
	return []string{
		"umono_" + tag + "_Linux_x86_64.tar.gz",
		"umono_" + tag + "_Linux_arm64.tar.gz",
		"umono_" + tag + "_Darwin_x86_64.tar.gz",
		"umono_" + tag + "_Darwin_arm64.tar.gz",
	}
}

// cliArchives returns the release archive names published for the umono
// command line tool.
func cliArchives(tag string) []string {
	return []string{
		"umono-cli_" + tag + "_linux_amd64.tar.gz",
		"umono-cli_" + tag + "_linux_arm64.tar.gz",
		"umono-cli_" + tag + "_darwin_amd64.tar.gz",
		"umono-cli_" + tag + "_darwin_arm64.tar.gz",
	}
}

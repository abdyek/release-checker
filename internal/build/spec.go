// Package build describes how the release artifacts of the umono project and
// of its companion command line tool are built.
//
// The release checker rebuilds a release the way the GoReleaser configuration
// of the product builds it: it clones the repository of the product, builds
// the binary for every target platform, builds the stylesheet of the product
// and collects the files that make up a release archive.
//
// The values of this package follow the .goreleaser.yaml and the release.yml
// of each product. When a product changes its release configuration and this
// file is not updated, the rebuilt release differs from the published one and
// the release checker refuses to sign it.
package build

import (
	"fmt"

	"github.com/umono-cms/release-checker/internal/product"
)

// Target is a platform a product is built for.
type Target struct {
	// GOOS is the operating system of the target, such as "linux".
	GOOS string
	// GOARCH is the architecture of the target, such as "amd64".
	GOARCH string
}

// Tailwind describes the Tailwind CSS build of a product that ships a
// stylesheet.
type Tailwind struct {
	// Version is the version of Tailwind CSS the build uses, with its
	// leading "v", such as "v4.1.18".
	Version string
	// Input is the path of the CSS file the build starts from, relative to
	// the root of the repository.
	Input string
	// Output is the path of the CSS file the build writes, relative to the
	// root of the repository.
	Output string
	// BaseURL is the base URL the Tailwind CSS releases are downloaded from,
	// such as "https://github.com/tailwindlabs/tailwindcss/releases/download".
	// The URL of an asset is the base URL, the version and the name of the
	// asset, joined by slashes.
	BaseURL string
	// SHA256 maps the name of a Tailwind CSS asset, such as
	// "tailwindcss-linux-x64", to the SHA-256 digest of the asset, written
	// in lowercase hexadecimal.
	SHA256 map[string]string
}

// Asset returns the name of the Tailwind CSS asset that holds the standalone
// binary for the given platform.
//
// The assets are published for the platforms the products are released for;
// any other platform yields an error that names it.
func (t *Tailwind) Asset(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "tailwindcss-linux-x64", nil
	case "linux/arm64":
		return "tailwindcss-linux-arm64", nil
	case "darwin/amd64":
		return "tailwindcss-macos-x64", nil
	case "darwin/arm64":
		return "tailwindcss-macos-arm64", nil
	default:
		return "", fmt.Errorf("tailwindcss has no asset for %s/%s", goos, goarch)
	}
}

// Spec describes how a product is built and what a release of it holds.
type Spec struct {
	// CloneURL is the URL of the repository the product is cloned from.
	CloneURL string
	// Main is the path of the main package of the product, such as
	// "./cmd/umono".
	Main string
	// Binary is the name of the binary the build produces.
	Binary string
	// VersionVar is the name of the variable that holds the version of the
	// product, such as "github.com/umono-cms/umono.Version".
	VersionVar string
	// Files are the names of the files that are part of a release, in the
	// order they are archived.
	Files []string
	// Targets are the platforms the product is built for, in the order of
	// the release archives.
	Targets []Target
	// Tailwind describes the Tailwind CSS build of the product. It is nil
	// for a product that ships no stylesheet.
	Tailwind *Tailwind
}

// LDFlags returns the linker flags that set the version of the binary of the
// product.
//
// The version is the release version, that is the tag of the release without
// its leading "v".
func (s Spec) LDFlags(version string) string {
	return "-s -w -X " + s.VersionVar + "=" + version
}

// For returns the build specification of the given product.
//
// The values follow the .goreleaser.yaml and the release.yml of the product.
// When a product changes its release configuration and this file is not
// updated, the rebuilt release differs from the published one and the release
// checker refuses to sign it: a release that cannot be signed, never a
// release that can be signed in error.
func For(p product.Product) Spec {
	switch p.Name {
	case "umono":
		return Spec{
			CloneURL:   "https://github.com/umono-cms/umono.git",
			Main:       "./cmd/umono",
			Binary:     "umono",
			VersionVar: "github.com/umono-cms/umono.Version",
			Files: []string{
				"README.md",
				"LICENSE",
				".env.example",
				"umono.json",
			},
			Targets: targets(),
			Tailwind: &Tailwind{
				Version: "v4.1.18",
				Input:   "assets/input.css",
				Output:  "public/css/style.css",
				BaseURL: "https://github.com/tailwindlabs/tailwindcss/releases/download",
				SHA256: map[string]string{
					"tailwindcss-linux-x64":   "737becf8d4ad1115ea98df69fa94026d402ca8feb91306a035b5b004167da8dd",
					"tailwindcss-linux-arm64": "7a7702db6c93718a9b6655d455304edda18600f5a4f195242342ed3b5b70ebe8",
					"tailwindcss-macos-x64":   "1e8a77fd796a3a4aa3d8727887de926ef9d38477aba113fd7c32c0d31a32a3ab",
					"tailwindcss-macos-arm64": "7f27711dceac1a580b6ad58ddac46e59202c85a6c16f2f08f6fdcdee261008e1",
				},
			},
		}
	case "cli":
		return Spec{
			CloneURL:   "https://github.com/umono-cms/cli.git",
			Main:       "./main.go",
			Binary:     "umono",
			VersionVar: "github.com/umono-cms/cli/internal/version.Version",
			Files: []string{
				"README.md",
				"LICENSE",
			},
			Targets:  targets(),
			Tailwind: nil,
		}
	default:
		panic(fmt.Sprintf("build: unknown product %q", p.Name))
	}
}

// targets returns the platforms the products are built for, in the order of
// the release archives.
func targets() []Target {
	return []Target{
		{GOOS: "linux", GOARCH: "amd64"},
		{GOOS: "linux", GOARCH: "arm64"},
		{GOOS: "darwin", GOARCH: "amd64"},
		{GOOS: "darwin", GOARCH: "arm64"},
	}
}

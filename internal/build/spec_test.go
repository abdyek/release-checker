package build

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/product"
)

// products returns the products the build specifications are written for.
func products(t *testing.T) []product.Product {
	t.Helper()

	var all []product.Product
	for _, name := range []string{"umono", "cli"} {
		p, err := product.Lookup(name)
		if err != nil {
			t.Fatalf("Lookup(%q) returned error: %v", name, err)
		}
		all = append(all, p)
	}
	return all
}

func TestSpecLDFlags(t *testing.T) {
	tests := []struct {
		product string
		version string
		want    string
	}{
		{
			product: "umono",
			version: "0.11.0",
			want:    "-s -w -X github.com/umono-cms/umono.Version=0.11.0",
		},
		{
			product: "cli",
			version: "0.6.0",
			want:    "-s -w -X github.com/umono-cms/cli/internal/version.Version=0.6.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.product, func(t *testing.T) {
			p, err := product.Lookup(tt.product)
			if err != nil {
				t.Fatalf("Lookup(%q) returned error: %v", tt.product, err)
			}
			s := For(p)
			if got := s.LDFlags(tt.version); got != tt.want {
				t.Errorf("LDFlags(%q) = %q, want %q", tt.version, got, tt.want)
			}
		})
	}
}

func TestSpecTargets(t *testing.T) {
	want := []Target{
		{GOOS: "linux", GOARCH: "amd64"},
		{GOOS: "linux", GOARCH: "arm64"},
		{GOOS: "darwin", GOARCH: "amd64"},
		{GOOS: "darwin", GOARCH: "arm64"},
	}

	for _, p := range products(t) {
		t.Run(p.Name, func(t *testing.T) {
			s := For(p)
			if !reflect.DeepEqual(s.Targets, want) {
				t.Errorf("Targets = %v, want %v", s.Targets, want)
			}
			if got, want := len(s.Targets), len(p.Archives("v0.11.0")); got != want {
				t.Errorf("len(Targets) = %d, want %d", got, want)
			}
		})
	}
}

func TestSpecFiles(t *testing.T) {
	tests := []struct {
		product string
		want    []string
	}{
		{
			product: "umono",
			want:    []string{"README.md", "LICENSE", ".env.example", "umono.json"},
		},
		{
			product: "cli",
			want:    []string{"README.md", "LICENSE"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.product, func(t *testing.T) {
			p, err := product.Lookup(tt.product)
			if err != nil {
				t.Fatalf("Lookup(%q) returned error: %v", tt.product, err)
			}
			s := For(p)
			if !reflect.DeepEqual(s.Files, tt.want) {
				t.Errorf("Files = %v, want %v", s.Files, tt.want)
			}
		})
	}
}

func TestSpecBuild(t *testing.T) {
	tests := []struct {
		product    string
		cloneURL   string
		main       string
		binary     string
		versionVar string
	}{
		{
			product:    "umono",
			cloneURL:   "https://github.com/umono-cms/umono.git",
			main:       "./cmd/umono",
			binary:     "umono",
			versionVar: "github.com/umono-cms/umono.Version",
		},
		{
			product:    "cli",
			cloneURL:   "https://github.com/umono-cms/cli.git",
			main:       "./main.go",
			binary:     "umono",
			versionVar: "github.com/umono-cms/cli/internal/version.Version",
		},
	}

	for _, tt := range tests {
		t.Run(tt.product, func(t *testing.T) {
			p, err := product.Lookup(tt.product)
			if err != nil {
				t.Fatalf("Lookup(%q) returned error: %v", tt.product, err)
			}
			s := For(p)
			if s.CloneURL != tt.cloneURL {
				t.Errorf("CloneURL = %q, want %q", s.CloneURL, tt.cloneURL)
			}
			if s.Main != tt.main {
				t.Errorf("Main = %q, want %q", s.Main, tt.main)
			}
			if s.Binary != tt.binary {
				t.Errorf("Binary = %q, want %q", s.Binary, tt.binary)
			}
			if s.VersionVar != tt.versionVar {
				t.Errorf("VersionVar = %q, want %q", s.VersionVar, tt.versionVar)
			}
		})
	}
}

func TestTailwindAsset(t *testing.T) {
	tests := []struct {
		goos   string
		goarch string
		want   string
	}{
		{goos: "linux", goarch: "amd64", want: "tailwindcss-linux-x64"},
		{goos: "linux", goarch: "arm64", want: "tailwindcss-linux-arm64"},
		{goos: "darwin", goarch: "amd64", want: "tailwindcss-macos-x64"},
		{goos: "darwin", goarch: "arm64", want: "tailwindcss-macos-arm64"},
	}

	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("Lookup returned error: %v", err)
	}
	tailwind := For(p).Tailwind
	if tailwind == nil {
		t.Fatal("Tailwind is nil, want the Tailwind build of umono")
	}

	for _, tt := range tests {
		t.Run(tt.goos+"/"+tt.goarch, func(t *testing.T) {
			got, err := tailwind.Asset(tt.goos, tt.goarch)
			if err != nil {
				t.Fatalf("Asset(%q, %q) returned error: %v", tt.goos, tt.goarch, err)
			}
			if got != tt.want {
				t.Errorf("Asset(%q, %q) = %q, want %q", tt.goos, tt.goarch, got, tt.want)
			}
		})
	}
}

func TestTailwindAssetUnknownPlatform(t *testing.T) {
	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("Lookup returned error: %v", err)
	}
	tailwind := For(p).Tailwind
	if tailwind == nil {
		t.Fatal("Tailwind is nil, want the Tailwind build of umono")
	}

	got, err := tailwind.Asset("windows", "amd64")
	if err == nil {
		t.Fatalf("Asset(%q, %q) = %q, want error", "windows", "amd64", got)
	}
	if !strings.Contains(err.Error(), "windows/amd64") {
		t.Errorf("Asset(%q, %q) error = %q, want it to name the platform", "windows", "amd64", err)
	}
}

func TestTailwindSHA256(t *testing.T) {
	digest := regexp.MustCompile(`^[0-9a-f]{64}$`)

	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("Lookup returned error: %v", err)
	}
	tailwind := For(p).Tailwind
	if tailwind == nil {
		t.Fatal("Tailwind is nil, want the Tailwind build of umono")
	}

	for asset, sum := range tailwind.SHA256 {
		t.Run(asset, func(t *testing.T) {
			if !digest.MatchString(sum) {
				t.Errorf("SHA256[%q] = %q, want 64 lowercase hexadecimal digits", asset, sum)
			}
		})
	}
}

func TestTailwindOfCLIIsNil(t *testing.T) {
	p, err := product.Lookup("cli")
	if err != nil {
		t.Fatalf("Lookup returned error: %v", err)
	}
	if got := For(p).Tailwind; got != nil {
		t.Errorf("Tailwind = %v, want nil", got)
	}
}

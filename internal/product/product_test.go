package product

import (
	"reflect"
	"strings"
	"testing"
)

func TestProductFiles(t *testing.T) {
	tests := []struct {
		name string
		tag  string
		want []string
	}{
		{
			name: "umono",
			tag:  "v0.11.0",
			want: []string{
				"umono_v0.11.0_Linux_x86_64.tar.gz",
				"umono_v0.11.0_Linux_arm64.tar.gz",
				"umono_v0.11.0_Darwin_x86_64.tar.gz",
				"umono_v0.11.0_Darwin_arm64.tar.gz",
				"umono.json",
				"checksums.txt",
				"checksums.txt.minisig",
			},
		},
		{
			name: "cli",
			tag:  "v0.11.0",
			want: []string{
				"umono-cli_v0.11.0_linux_amd64.tar.gz",
				"umono-cli_v0.11.0_linux_arm64.tar.gz",
				"umono-cli_v0.11.0_darwin_amd64.tar.gz",
				"umono-cli_v0.11.0_darwin_arm64.tar.gz",
				"checksums.txt",
				"checksums.txt.minisig",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Lookup(tt.name)
			if err != nil {
				t.Fatalf("Lookup(%q) returned error: %v", tt.name, err)
			}
			if got := p.Files(tt.tag); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Files(%q) = %v, want %v", tt.tag, got, tt.want)
			}
		})
	}
}

func TestLookupUnknown(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "umono-cms/umono", want: "umono-cms/umono"},
		{name: "unknown", want: "unknown"},
		{name: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Lookup(tt.name)
			if err == nil {
				t.Fatalf("Lookup(%q) = %v, want error", tt.name, p)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Lookup(%q) error = %q, want it to contain %q", tt.name, err, tt.want)
			}
			for _, known := range []string{"umono", "cli"} {
				if !strings.Contains(err.Error(), known) {
					t.Errorf("Lookup(%q) error = %q, want it to mention %q", tt.name, err, known)
				}
			}
		})
	}
}

func TestProductLimit(t *testing.T) {
	p, err := Lookup("umono")
	if err != nil {
		t.Fatalf("Lookup returned error: %v", err)
	}

	tests := []struct {
		name string
		file string
		want int64
	}{
		{name: "signature", file: SignatureFile, want: SignatureLimit},
		{name: "checksums", file: ChecksumsFile, want: ChecksumsLimit},
		{name: "manifest", file: ManifestFile, want: ManifestLimit},
		{name: "archive", file: "umono_v0.11.0_Linux_x86_64.tar.gz", want: ArchiveLimit},
		{name: "unknown", file: "unknown.bin", want: ArchiveLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := p.Limit(tt.file); got != tt.want {
				t.Errorf("Limit(%q) = %d, want %d", tt.file, got, tt.want)
			}
		})
	}
}

func TestProductRef(t *testing.T) {
	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "umono", tag: "v0.11.0", want: "umono@v0.11.0"},
		{name: "cli", tag: "v0.6.0", want: "cli@v0.6.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Lookup(tt.name)
			if err != nil {
				t.Fatalf("Lookup(%q) returned error: %v", tt.name, err)
			}
			if got := p.Ref(tt.tag); got != tt.want {
				t.Errorf("Ref(%q) = %q, want %q", tt.tag, got, tt.want)
			}
		})
	}
}

func TestValidTag(t *testing.T) {
	tests := []struct {
		tag  string
		want bool
	}{
		{tag: "v0.11.0", want: true},
		{tag: "v1.0.0", want: true},
		{tag: "v0.9.3", want: true},
		{tag: "v0.12.0-rc.1", want: false},
		{tag: "v0.12.0+build.1", want: false},
		{tag: "v0.12", want: false},
		{tag: "0.12.0", want: false},
		{tag: "v0.012.0", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			if got := ValidTag(tt.tag); got != tt.want {
				t.Errorf("ValidTag(%q) = %t, want %t", tt.tag, got, tt.want)
			}
		})
	}
}

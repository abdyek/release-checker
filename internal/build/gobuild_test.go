package build

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// repository makes a git repository in a temporary directory, with the given
// tag, and returns the path of the directory.
//
// The repository holds a go.mod that asks for the toolchain that runs the
// tests, so that the build of the tests needs no Go to be downloaded.
//
// The repository holds a LICENSE and a script run.sh, committed with the mode
// 0755, so that the permissions of the files of a release can be told from
// the permissions of the other files.
func repository(t *testing.T, tag string) string {
	t.Helper()

	dir := t.TempDir()

	write(t, dir, "go.mod", "module example.com/app\n\ngo 1.26.0\n\ntoolchain "+runtime.Version()+"\n")
	write(t, dir, "main.go", "package main\n\nvar Version string\n\nfunc main() {\n\tprintln(Version)\n}\n")
	write(t, dir, "README.md", "# app\n")
	write(t, dir, "LICENSE", "MIT\n")
	write(t, dir, "run.sh", "#!/bin/sh\n\necho app\n")

	if err := os.Chmod(filepath.Join(dir, "run.sh"), 0o755); err != nil {
		t.Fatalf("chmod run.sh: %v", err)
	}

	git(t, dir, "init", "--quiet")
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "initial")
	git(t, dir, "tag", tag)

	return dir
}

// write writes the file with the given name and contents in the given
// directory.
func write(t *testing.T, dir, name, contents string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// git runs a git command in the given directory.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, stderr.String())
	}
}

// clone clones the repository with the given tag into a temporary directory
// and returns the path of the clone.
func clone(t *testing.T, tag string) string {
	t.Helper()

	repo := repository(t, tag)
	dir := filepath.Join(t.TempDir(), "clone")

	if err := Clone(context.Background(), repo, tag, dir); err != nil {
		t.Fatalf("Clone returned error: %v", err)
	}
	return dir
}

// toolchainOf returns the toolchain of the go.mod of the given directory.
func toolchainOf(t *testing.T, dir string) string {
	t.Helper()

	goMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	toolchain, err := Toolchain(goMod)
	if err != nil {
		t.Fatalf("Toolchain returned error: %v", err)
	}
	return toolchain
}

func TestClone(t *testing.T) {
	repo := repository(t, "v0.11.0")
	dir := filepath.Join(t.TempDir(), "clone")

	if err := Clone(context.Background(), repo, "v0.11.0", dir); err != nil {
		t.Fatalf("Clone returned error: %v", err)
	}

	for _, name := range []string{"go.mod", "main.go", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("the clone holds no %s: %v", name, err)
		}
	}

	if got, want := toolchainOf(t, dir), runtime.Version(); got != want {
		t.Errorf("Toolchain = %q, want %q", got, want)
	}
}

func TestCloneOfUnknownTag(t *testing.T) {
	repo := repository(t, "v0.11.0")
	dir := filepath.Join(t.TempDir(), "clone")

	err := Clone(context.Background(), repo, "v0.12.0", dir)
	if err == nil {
		t.Fatal("Clone of an unknown tag returned no error")
	}
}

func TestToolchain(t *testing.T) {
	tests := []struct {
		name  string
		goMod string
		want  string
		fails bool
	}{
		{
			name:  "a toolchain line",
			goMod: "module example.com/app\n\ngo 1.26.0\n\ntoolchain go1.27.5\n",
			want:  "go1.27.5",
		},
		{
			name:  "a toolchain line without a version",
			goMod: "module example.com/app\n\ngo 1.26.0\n\ntoolchain\n",
			fails: true,
		},
		{
			name:  "no toolchain line",
			goMod: "module example.com/app\n\ngo 1.26.0\n",
			fails: true,
		},
		{
			name:  "a toolchain that is not a version of Go",
			goMod: "module example.com/app\n\ngo 1.26.0\n\ntoolchain default\n",
			fails: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Toolchain([]byte(tt.goMod))
			if tt.fails {
				if err == nil {
					t.Fatalf("Toolchain = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Toolchain returned error: %v", err)
			}
			if got != tt.want {
				t.Errorf("Toolchain = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBinary(t *testing.T) {
	src := clone(t, "v0.11.0")
	toolchain := toolchainOf(t, src)

	s := Spec{Main: ".", Binary: "app", VersionVar: "main.Version"}
	target := Target{GOOS: "linux", GOARCH: "amd64"}
	outDir := filepath.Join(t.TempDir(), "out")

	path, err := Binary(context.Background(), src, s, target, "0.11.0", toolchain, outDir)
	if err != nil {
		t.Fatalf("Binary returned error: %v", err)
	}

	if want := filepath.Join(outDir, "app"); path != want {
		t.Errorf("Binary = %q, want %q", path, want)
	}

	info, err := buildinfo.ReadFile(path)
	if err != nil {
		t.Fatalf("read the build info: %v", err)
	}

	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}

	if got, want := settings["-trimpath"], "true"; got != want {
		t.Errorf("the build setting -trimpath = %q, want %q", got, want)
	}
	if got, want := settings["CGO_ENABLED"], "0"; got != want {
		t.Errorf("the build setting CGO_ENABLED = %q, want %q", got, want)
	}
	if got, want := settings["vcs.modified"], "false"; got != want {
		t.Errorf("the build setting vcs.modified = %q, want %q", got, want)
	}
	if got, want := info.Main.Version, "v0.11.0"; got != want {
		t.Errorf("Main.Version = %q, want %q", got, want)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the binary: %v", err)
	}
	if !bytes.Contains(data, []byte("0.11.0")) {
		t.Error("the binary holds no version")
	}
}

func TestBinaryIsTheSameEveryTime(t *testing.T) {
	src := clone(t, "v0.11.0")
	toolchain := toolchainOf(t, src)

	s := Spec{Main: ".", Binary: "app", VersionVar: "main.Version"}
	target := Target{GOOS: "linux", GOARCH: "amd64"}

	var builds [][]byte
	for _, name := range []string{"first", "second"} {
		outDir := filepath.Join(t.TempDir(), name)

		path, err := Binary(context.Background(), src, s, target, "0.11.0", toolchain, outDir)
		if err != nil {
			t.Fatalf("Binary returned error: %v", err)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read the binary: %v", err)
		}
		builds = append(builds, data)
	}

	if !bytes.Equal(builds[0], builds[1]) {
		t.Error("the two builds differ")
	}
}

package build

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/umono-cms/release-checker/internal/archive"
)

// Result describes a rebuilt release: the files the archives of the release
// must hold and the contents of the files of the release.
type Result struct {
	// Archives holds the expected inside of every archive of the release, in
	// the order of the targets of the specification.
	//
	// The entries of an archive are the files of the release, by name, with
	// their permissions, their size and the SHA-256 digest of their
	// contents.
	Archives []map[string]archive.File
	// Files holds the contents of the files of the release, by name, as they
	// are at the tag.
	Files map[string][]byte
}

// Build rebuilds the release of the given specification at the given tag and
// returns the files the archives of the release must hold.
//
// The build happens in the given directory, which must be empty and is
// removed by the caller: the clone of the repository of the product, the
// Tailwind CSS binary and the binaries of the targets are written into it.
//
// The build is the build the release makes: the repository is cloned at the
// tag, the stylesheet is built with Tailwind CSS, the files of the release
// are read from the tree of the tag and the binaries are built with the
// toolchain of the go.mod of the product.
//
// The error of a step is wrapped with the name of the step, so that the
// caller knows where the build failed.
func Build(ctx context.Context, s Spec, tag, work string) (Result, error) {
	src := filepath.Join(work, "src")

	if err := Clone(ctx, s.CloneURL, tag, src); err != nil {
		return Result{}, fmt.Errorf("clone: %w", err)
	}

	goMod, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return Result{}, fmt.Errorf("go.mod: %w", err)
	}

	toolchain, err := Toolchain(goMod)
	if err != nil {
		return Result{}, fmt.Errorf("toolchain: %w", err)
	}

	if s.Tailwind != nil {
		if err := stylesheet(ctx, s, src, work); err != nil {
			return Result{}, fmt.Errorf("tailwind: %w", err)
		}
	}

	contents, modes, err := releaseFiles(ctx, src, s.Files)
	if err != nil {
		return Result{}, fmt.Errorf("files: %w", err)
	}

	result := Result{
		Archives: make([]map[string]archive.File, 0, len(s.Targets)),
		Files:    make(map[string][]byte, len(s.Files)),
	}

	for _, name := range s.Files {
		result.Files[name] = contents[name]
	}

	for _, t := range s.Targets {
		files, err := target(ctx, src, s, t, tag, toolchain, work, contents, modes)
		if err != nil {
			return Result{}, fmt.Errorf("build %s/%s: %w", t.GOOS, t.GOARCH, err)
		}
		result.Archives = append(result.Archives, files)
	}

	return result, nil
}

// stylesheet builds the stylesheet of the product with Tailwind CSS.
//
// The Tailwind CSS binary is downloaded for the platform of the machine the
// build runs on and is written into the directory tailwind of the work
// directory.
func stylesheet(ctx context.Context, s Spec, src, work string) error {
	dir := filepath.Join(work, "tailwind")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	bin, err := s.Tailwind.Fetch(ctx, http.DefaultClient, runtime.GOOS, runtime.GOARCH, dir)
	if err != nil {
		return err
	}

	return s.Tailwind.Run(ctx, bin, src)
}

// releaseFiles reads the files of the release from the clone of the
// repository and returns their contents and their permissions.
//
// The contents are read from the tree of the clone and the permissions are
// read from git: the permissions of a file of the release are the
// permissions the file was committed with, not the permissions it happens to
// have on the disk of the machine the build runs on.
func releaseFiles(ctx context.Context, src string, names []string) (map[string][]byte, map[string]fs.FileMode, error) {
	contents := make(map[string][]byte, len(names))
	modes := make(map[string]fs.FileMode, len(names))

	for _, name := range names {
		path := filepath.Join(src, name)

		info, err := os.Lstat(path)
		if err != nil {
			return nil, nil, fmt.Errorf("file %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("file %s: not a regular file", name)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("file %s: %w", name, err)
		}

		mode, err := fileMode(ctx, src, name)
		if err != nil {
			return nil, nil, err
		}

		contents[name] = data
		modes[name] = mode
	}

	return contents, modes, nil
}

// fileMode returns the permissions of the file with the given name, as they
// are in the index of the repository.
//
// The mode comes from git and not from the disk: the umask of the machine
// the build runs on must not change the release.
func fileMode(ctx context.Context, src, name string) (fs.FileMode, error) {
	out, err := output(ctx, src, "git", "-C", src, "ls-files", "-s", "--", name)
	if err != nil {
		return 0, fmt.Errorf("file %s: %w", name, err)
	}

	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0, fmt.Errorf("file %s: git holds no such file", name)
	}

	switch fields[0] {
	case "100644":
		return 0o644, nil
	case "100755":
		return 0o755, nil
	default:
		return 0, fmt.Errorf("file %s: git holds the mode %q, want 100644 or 100755", name, fields[0])
	}
}

// target builds the binary of the release for the given target and returns
// the files the archive of the target must hold.
//
// The archive holds the binary of the product and the files of the release,
// with the permissions they were committed with.
func target(ctx context.Context, src string, s Spec, t Target, tag, toolchain, work string, contents map[string][]byte, modes map[string]fs.FileMode) (map[string]archive.File, error) {
	outDir := filepath.Join(work, "out", t.GOOS+"_"+t.GOARCH)

	path, err := Binary(ctx, src, s, t, strings.TrimPrefix(tag, "v"), toolchain, outDir)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	files := map[string]archive.File{
		s.Binary: archive.FileOf(data, 0o755),
	}

	for _, name := range s.Files {
		files[name] = archive.FileOf(contents[name], modes[name])
	}

	return files, nil
}

// output runs the given command in the given directory and returns its
// standard output.
//
// The standard error of the command is captured and reported in the error of
// a command that fails, like the run function does.
func output(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, failure(commandLine(name, args), err, stderr.Bytes())
	}

	return stdout.Bytes(), nil
}

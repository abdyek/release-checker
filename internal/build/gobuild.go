package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// maxStderr is the maximum number of bytes of the standard error of a command
// that are reported in an error.
const maxStderr = 4096

// Clone clones the repository at the given URL into the given directory, at
// the given tag.
//
// The clone is shallow and holds the tag alone, like the clone the release
// build makes: the release is built from the tree of the tag and from nothing
// else.
//
// The command is run with the given context. When the git command fails, the
// returned error holds the command, the error of the command and the first
// bytes of its standard error.
func Clone(ctx context.Context, url, tag, dir string) error {
	args := []string{
		"-c", "advice.detachedHead=false",
		"-c", "core.autocrlf=false",
		"clone",
		"--quiet",
		"--depth", "1",
		"--branch", tag,
		url,
		dir,
	}

	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")

	return run(ctx, "", env, "git", args...)
}

// Toolchain returns the toolchain of the given go.mod file.
//
// The toolchain is the version of Go the go.mod asks for, such as "go1.27.5".
// The release is built with that exact version of Go, so a go.mod without a
// toolchain, or with a toolchain that is not a version of Go, is an error.
func Toolchain(goMod []byte) (string, error) {
	for _, line := range strings.Split(string(goMod), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "toolchain" {
			continue
		}

		if len(fields) < 2 {
			return "", errors.New("the toolchain line of the go.mod has no version")
		}

		version := fields[1]
		if !strings.HasPrefix(version, "go") {
			return "", fmt.Errorf("the toolchain %q of the go.mod is not a version of Go", version)
		}
		return version, nil
	}

	return "", errors.New("the go.mod has no toolchain line")
}

// Binary builds the binary of the product for the given target and returns
// the path of the binary.
//
// The build runs in the directory src, which holds the clone of the repository
// of the product, and writes the binary into the directory outDir. The
// directory outDir must be outside src: a binary written into the clone makes
// the tree of the clone dirty and the build differs from the release build.
//
// The binary keeps the name of the binary of the product, without the name of
// the target: the darwin linker signs the binary under its file name.
//
// The build is the build the release makes: the paths of the source are
// trimmed, the version of the product is set with the linker flags of the
// specification and the toolchain of the go.mod of the product is the
// toolchain of the build.
//
// The command is run with the given context. When the go command fails, the
// returned error holds the command, the error of the command and the first
// bytes of its standard error.
func Binary(ctx context.Context, src string, s Spec, t Target, version, toolchain, outDir string) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", outDir, err)
	}

	out := filepath.Join(outDir, s.Binary)
	args := []string{
		"build",
		"-trimpath",
		"-ldflags=" + s.LDFlags(version),
		"-o", out,
		s.Main,
	}

	if err := run(ctx, src, environment(t, toolchain), "go", args...); err != nil {
		return "", err
	}
	return out, nil
}

// environment returns the environment of the go command of a build for the
// given target with the given toolchain.
//
// The environment of the caller holds the settings of the machine the build
// runs on, which are never the settings of the release build: the settings
// that change the result of the build are dropped and set again.
func environment(t Target, toolchain string) []string {
	dropped := map[string]bool{
		"CGO_ENABLED":  true,
		"GOOS":         true,
		"GOARCH":       true,
		"GOAMD64":      true,
		"GOARM64":      true,
		"GOFLAGS":      true,
		"GOEXPERIMENT": true,
		"GOFIPS140":    true,
		"GOWORK":       true,
		"GOTOOLCHAIN":  true,
	}

	env := make([]string, 0, len(os.Environ())+len(dropped)+2)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if dropped[name] {
			continue
		}
		env = append(env, entry)
	}

	env = append(env,
		"CGO_ENABLED=0",
		"GOOS="+t.GOOS,
		"GOARCH="+t.GOARCH,
		"GOFLAGS=",
		"GOEXPERIMENT=",
		"GOFIPS140=off",
		"GOWORK=off",
		"GOTOOLCHAIN="+toolchain,
	)

	switch t.GOARCH {
	case "amd64":
		env = append(env, "GOAMD64=v1")
	case "arm64":
		env = append(env, "GOARM64=v8.0")
	}

	return env
}

// run runs the given command in the given directory with the given
// environment.
//
// The standard output of the command is dropped and its standard error is
// captured. When the command fails, the returned error holds the command, the
// error of the command and the first bytes of its standard error.
func run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = io.Discard

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return failure(commandLine(name, args), err, stderr.Bytes())
	}
	return nil
}

// failure returns the error of a command that failed.
func failure(command string, err error, stderr []byte) error {
	return fmt.Errorf("%s: %w: %s", command, err, excerpt(stderr))
}

// commandLine returns the command line of a command.
func commandLine(name string, args []string) string {
	return strings.TrimSpace(name + " " + strings.Join(args, " "))
}

// excerpt returns the standard error of a command, trimmed and cut to the
// first bytes that are reported.
func excerpt(stderr []byte) string {
	if len(stderr) > maxStderr {
		stderr = stderr[:maxStderr]
	}
	return strings.TrimSpace(string(stderr))
}

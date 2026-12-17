package build

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/archive"
)

// spec returns the build specification of the repository with the given
// path, with the given files.
func spec(repo string, files []string) Spec {
	return Spec{
		CloneURL:   repo,
		Main:       ".",
		Binary:     "app",
		VersionVar: "main.Version",
		Files:      files,
		Targets: []Target{
			{GOOS: "linux", GOARCH: "amd64"},
			{GOOS: "darwin", GOARCH: "arm64"},
		},
	}
}

func TestBuild(t *testing.T) {
	repo := repository(t, "v0.11.0")
	s := spec(repo, []string{"README.md", "LICENSE", "run.sh"})

	result, err := Build(context.Background(), s, "v0.11.0", t.TempDir())
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	if got, want := len(result.Archives), len(s.Targets); got != want {
		t.Fatalf("len(Archives) = %d, want %d", got, want)
	}

	readme, err := os.ReadFile(filepath.Join(repo, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}

	script, err := os.ReadFile(filepath.Join(repo, "run.sh"))
	if err != nil {
		t.Fatalf("read run.sh: %v", err)
	}

	for i, files := range result.Archives {
		app, ok := files["app"]
		if !ok {
			t.Errorf("the archive %d holds no app", i)
		} else if got, want := app.Mode, fs.FileMode(0o755); got != want {
			t.Errorf("the app of the archive %d has mode %#o, want %#o", i, got, want)
		}

		for _, name := range s.Files {
			if _, ok := files[name]; !ok {
				t.Errorf("the archive %d holds no %s", i, name)
			}
		}

		if got, want := files["README.md"], archive.FileOf(readme, 0o644); got != want {
			t.Errorf("the README.md of the archive %d is %+v, want %+v", i, got, want)
		}

		if got, want := files["run.sh"], archive.FileOf(script, 0o755); got != want {
			t.Errorf("the run.sh of the archive %d is %+v, want %+v", i, got, want)
		}
	}

	if got, want := result.Files["README.md"], readme; !bytes.Equal(got, want) {
		t.Errorf("Files[README.md] = %q, want %q", got, want)
	}

	if result.Archives[0]["app"].SHA256 == result.Archives[1]["app"].SHA256 {
		t.Error("the two binaries are the same")
	}
}

func TestBuildOfAFileThatIsNotInTheRepository(t *testing.T) {
	repo := repository(t, "v0.11.0")
	s := spec(repo, []string{"README.md", "CHANGELOG.md"})

	_, err := Build(context.Background(), s, "v0.11.0", t.TempDir())
	if err == nil {
		t.Fatal("Build of a file that is not in the repository returned no error")
	}

	if !strings.Contains(err.Error(), "CHANGELOG.md") {
		t.Errorf("the error %q does not name CHANGELOG.md", err)
	}
}

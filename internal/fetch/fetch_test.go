package fetch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/draft"
	"github.com/umono-cms/release-checker/internal/product"
)

// fakeInfo is the release information reported by the fake gh command. It
// holds an asset that is over its limit, the signature file, and an asset
// that is not a file of the release.
const fakeInfo = `{
  "tagName": "v0.11.0",
  "name": "umono v0.11.0",
  "isDraft": true,
  "assets": [
    {
      "name": "umono_v0.11.0_Linux_x86_64.tar.gz",
      "size": 12345,
      "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    },
    {
      "name": "umono.json",
      "size": 512
    },
    {
      "name": "checksums.txt",
      "size": 128
    },
    {
      "name": "checksums.txt.minisig",
      "size": 8192
    },
    {
      "name": "extra.txt",
      "size": 42
    }
  ],
  "unknownField": "ignored"
}`

func TestDraft(t *testing.T) {
	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}

	gh, log := fakeGH(t, false)
	dir := t.TempDir()

	f := Fetcher{GH: gh}
	if err := f.Draft(context.Background(), p, "v0.11.0", dir); err != nil {
		t.Fatalf("Draft returned error: %v", err)
	}

	assets := filepath.Join(dir, draft.AssetsDir)

	want := []string{
		"release view v0.11.0 -R umono-cms/umono --json tagName,name,isDraft,assets",
		"release download v0.11.0 -R umono-cms/umono -D " + assets +
			" -p umono_v0.11.0_Linux_x86_64.tar.gz -p umono.json -p checksums.txt",
	}
	got := logged(t, log)
	if len(got) != len(want) {
		t.Fatalf("the fake gh was called %d times, want %d: %q", len(got), len(want), got)
	}
	for i, line := range want {
		if got[i] != line {
			t.Errorf("call %d = %q, want %q", i, got[i], line)
		}
	}

	path := filepath.Join(dir, draft.InfoFile)
	info, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", draft.InfoFile, err)
	}
	if string(info) != fakeInfo {
		t.Errorf("%s = %q, want %q", draft.InfoFile, info, fakeInfo)
	}
	mode, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", draft.InfoFile, err)
	}
	if mode.Mode().Perm() != 0o600 {
		t.Errorf("mode of %s = %v, want %v", draft.InfoFile, mode.Mode().Perm(), os.FileMode(0o600))
	}

	dirMode, err := os.Stat(assets)
	if err != nil {
		t.Fatalf("stat %s: %v", draft.AssetsDir, err)
	}
	if dirMode.Mode().Perm() != 0o700 {
		t.Errorf("mode of %s = %v, want %v", draft.AssetsDir, dirMode.Mode().Perm(), os.FileMode(0o700))
	}

	for _, name := range []string{"umono_v0.11.0_Linux_x86_64.tar.gz", "umono.json", "checksums.txt"} {
		if _, err := os.Stat(filepath.Join(assets, name)); err != nil {
			t.Errorf("asset %s was not downloaded: %v", name, err)
		}
	}

	for _, name := range []string{"checksums.txt.minisig", "extra.txt"} {
		if _, err := os.Stat(filepath.Join(assets, name)); !os.IsNotExist(err) {
			t.Errorf("asset %s was downloaded, want it not to be", name)
		}
		if strings.Contains(got[1], name) {
			t.Errorf("call %d = %q, want it not to mention %q", 1, got[1], name)
		}
	}
}

func TestDraftFailure(t *testing.T) {
	p, err := product.Lookup("umono")
	if err != nil {
		t.Fatalf("product.Lookup returned error: %v", err)
	}

	gh, _ := fakeGH(t, true)

	f := Fetcher{GH: gh}
	err = f.Draft(context.Background(), p, "v0.11.0", t.TempDir())
	if err == nil {
		t.Fatal("Draft returned no error, want one")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("Draft error = %q, want it to mention %q", err, "not found")
	}
}

// fakeGH writes a fake gh command in a temporary directory and returns its
// path along with the path of the file it logs its arguments to. The fake
// reports the given release information for the "release view" command and
// creates an empty file for every asset of the "release download" command.
// When fail is set, the fake reports an error and fails.
func fakeGH(t *testing.T, fail bool) (string, string) {
	t.Helper()

	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := filepath.Join(dir, "gh")

	content := "#!/bin/sh\n" +
		"echo \"$*\" >> " + quote(log) + "\n"

	if fail {
		content += "echo \"not found\" >&2\n" +
			"exit 1\n"
	} else {
		info := filepath.Join(dir, "release.json")
		if err := os.WriteFile(info, []byte(fakeInfo), 0o600); err != nil {
			t.Fatalf("write release information: %v", err)
		}

		content += "case \"$1 $2\" in\n" +
			"\"release view\")\n" +
			"cat " + quote(info) + "\n" +
			";;\n" +
			"\"release download\")\n" +
			"dir=\"\"\n" +
			"while [ $# -gt 0 ]; do\n" +
			"case \"$1\" in\n" +
			"-D) dir=\"$2\"; shift 2 ;;\n" +
			"-p) : > \"$dir/$2\"; shift 2 ;;\n" +
			"*) shift ;;\n" +
			"esac\n" +
			"done\n" +
			";;\n" +
			"esac\n"
	}

	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	return script, log
}

// logged returns the arguments of every call of the fake gh command, one per
// line of the log file.
func logged(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// quote returns the given string quoted for the shell.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

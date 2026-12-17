package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// tailwindScript is the Tailwind CSS binary the test server serves: it finds
// the argument that follows -o and writes "css" into the file it names.
const tailwindScript = `#!/bin/sh
while [ "$#" -gt 0 ]; do
	if [ "$1" = "-o" ]; then
		shift
		printf css > "$1"
		exit 0
	fi
	shift
done
exit 1
`

// tailwindServer returns a server that serves the Tailwind CSS binary of the
// test, and a counter of the requests the server received.
func tailwindServer(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()

	var requests atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		if r.URL.Path != "/v4.1.18/tailwindcss-linux-x64" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "text/x-shellscript")
		_, _ = w.Write([]byte(tailwindScript))
	}))
	t.Cleanup(srv.Close)

	return srv, &requests
}

// testTailwind returns the Tailwind CSS build the tests use, which downloads
// the binary of the test server.
func testTailwind(baseURL string) *Tailwind {
	return &Tailwind{
		Version: "v4.1.18",
		Input:   "in.css",
		Output:  "out/style.css",
		BaseURL: baseURL,
		SHA256: map[string]string{
			"tailwindcss-linux-x64": tailwindSum(tailwindScript),
		},
	}
}

// tailwindSum returns the SHA-256 digest of the given contents, written in
// lowercase hexadecimal.
func tailwindSum(contents string) string {
	sum := sha256.Sum256([]byte(contents))
	return hex.EncodeToString(sum[:])
}

func TestTailwindFetchAndRun(t *testing.T) {
	srv, _ := tailwindServer(t)
	tailwind := testTailwind(srv.URL)

	dir := t.TempDir()

	bin, err := tailwind.Fetch(context.Background(), srv.Client(), "linux", "amd64", dir)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}

	if want := filepath.Join(dir, "tailwindcss"); bin != want {
		t.Errorf("Fetch = %q, want %q", bin, want)
	}

	src := t.TempDir()
	if err := os.Mkdir(filepath.Join(src, "out"), 0o755); err != nil {
		t.Fatalf("create the out directory: %v", err)
	}

	if err := tailwind.Run(context.Background(), bin, src); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(src, "out", "style.css"))
	if err != nil {
		t.Fatalf("read the stylesheet: %v", err)
	}

	if got, want := string(data), "css"; got != want {
		t.Errorf("the stylesheet = %q, want %q", got, want)
	}
}

func TestTailwindFetchOfWrongHash(t *testing.T) {
	srv, _ := tailwindServer(t)
	tailwind := testTailwind(srv.URL)
	tailwind.SHA256["tailwindcss-linux-x64"] = tailwindSum("#!/bin/sh\nexit 1\n")

	dir := t.TempDir()

	_, err := tailwind.Fetch(context.Background(), srv.Client(), "linux", "amd64", dir)
	if err == nil {
		t.Fatal("Fetch of a wrong hash returned no error")
	}

	got, want := tailwindSum(tailwindScript), tailwindSum("#!/bin/sh\nexit 1\n")
	if !strings.Contains(err.Error(), got) || !strings.Contains(err.Error(), want) {
		t.Errorf("the error = %q, want the hashes %q and %q", err, got, want)
	}

	if _, err := os.Stat(filepath.Join(dir, "tailwindcss")); !os.IsNotExist(err) {
		t.Errorf("the file of the download is left behind: %v", err)
	}
}

func TestTailwindFetchOfUnknownAsset(t *testing.T) {
	srv, _ := tailwindServer(t)
	tailwind := testTailwind(srv.URL)

	dir := t.TempDir()

	_, err := tailwind.Fetch(context.Background(), srv.Client(), "linux", "arm64", dir)
	if err == nil {
		t.Fatal("Fetch of an asset the server does not serve returned no error")
	}

	if !strings.Contains(err.Error(), "404") {
		t.Errorf("the error = %q, want the status 404", err)
	}
}

func TestTailwindFetchOfUnknownPlatform(t *testing.T) {
	srv, requests := tailwindServer(t)
	tailwind := testTailwind(srv.URL)

	dir := t.TempDir()

	_, err := tailwind.Fetch(context.Background(), srv.Client(), "windows", "amd64", dir)
	if err == nil {
		t.Fatal("Fetch of an unknown platform returned no error")
	}

	if got := requests.Load(); got != 0 {
		t.Errorf("the server got %d requests, want none", got)
	}
}

package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
)

// entry describes an entry of a tar archive built by the tests.
type entry struct {
	name     string
	mode     int64
	typeflag byte
	data     string
	linkname string
	uid      int
	gid      int
	uname    string
	gname    string
	modTime  time.Time
}

// buildArchive builds a tar.gz archive holding the given entries and returns
// its content.
func buildArchive(t *testing.T, entries ...entry) []byte {
	t.Helper()

	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)
	tarWriter := tar.NewWriter(gz)

	for _, e := range entries {
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Typeflag: typeflag,
			Name:     e.name,
			Mode:     e.mode,
			Linkname: e.linkname,
			Uid:      e.uid,
			Gid:      e.gid,
			Uname:    e.uname,
			Gname:    e.gname,
			ModTime:  e.modTime,
		}
		if typeflag == tar.TypeReg {
			header.Size = int64(len(e.data))
		}

		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatalf("write header %s: %v", e.name, err)
		}
		if typeflag == tar.TypeReg {
			if _, err := tarWriter.Write([]byte(e.data)); err != nil {
				t.Fatalf("write %s: %v", e.name, err)
			}
		}
	}

	if err := tarWriter.Close(); err != nil {
		t.Fatalf("close tar archive: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip stream: %v", err)
	}

	return buf.Bytes()
}

// checkProblems checks that Compare returned the expected problems.
func checkProblems(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Compare returned %q, want %q", got, want)
	}
}

func TestFileOf(t *testing.T) {
	data := []byte("contents")

	file := FileOf(data, 0o644)

	if file.Mode != fs.FileMode(0o644) {
		t.Errorf("Mode = %#o, want %#o", file.Mode, fs.FileMode(0o644))
	}
	if file.Size != int64(len(data)) {
		t.Errorf("Size = %d, want %d", file.Size, len(data))
	}
	if file.SHA256 != sha256.Sum256(data) {
		t.Errorf("SHA256 = %x, want the digest of the content", file.SHA256)
	}
}

func TestCompareSameFiles(t *testing.T) {
	want := map[string]File{
		"umono":     FileOf([]byte("binary"), 0o755),
		"README.md": FileOf([]byte("# umono\n"), 0o644),
	}

	first := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary", modTime: time.Unix(0, 0), uid: 1000, gid: 1000, uname: "builder", gname: "builders"},
		entry{name: "README.md", mode: 0o644, data: "# umono\n", modTime: time.Unix(0, 0), uid: 1000, gid: 1000, uname: "builder", gname: "builders"},
	)
	second := buildArchive(t,
		entry{name: "README.md", mode: 0o644, data: "# umono\n", modTime: time.Now(), uid: 0, gid: 0, uname: "root", gname: "root"},
		entry{name: "umono", mode: 0o755, data: "binary", modTime: time.Now(), uid: 0, gid: 0, uname: "root", gname: "root"},
	)

	for i, data := range [][]byte{first, second} {
		problems := Compare(bytes.NewReader(data), want)
		if len(problems) != 0 {
			t.Errorf("archive %d: Compare returned %q, want no problem", i, problems)
		}
	}
}

func TestCompareChangedFile(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t, entry{name: "umono", mode: 0o755, data: "binarg"})

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{"umono differs from the build"})
}

func TestCompareExtraFile(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "extra.txt", mode: 0o644, data: "extra"},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{"extra.txt is not in the build"})
}

func TestCompareMissingFile(t *testing.T) {
	want := map[string]File{
		"a.txt": FileOf([]byte("a"), 0o644),
		"b.txt": FileOf([]byte("b"), 0o644),
		"c.txt": FileOf([]byte("c"), 0o644),
	}

	data := buildArchive(t, entry{name: "b.txt", mode: 0o644, data: "b"})

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"a.txt is missing",
		"c.txt is missing",
	})
}

func TestCompareSymlink(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "link", mode: 0o777, typeflag: tar.TypeSymlink, linkname: "umono"},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"link is a symlink, not a regular file",
	})
}

func TestCompareHardLink(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "link", mode: 0o644, typeflag: tar.TypeLink, linkname: "umono"},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"link is a hard link, not a regular file",
	})
}

func TestCompareDirectory(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "dir", mode: 0o755, typeflag: tar.TypeDir},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"dir is a directory, not a regular file",
	})
}

func TestCompareSpecialFile(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "dev", mode: 0o666, typeflag: tar.TypeChar},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"dev is a special file, not a regular file",
	})
}

func TestCompareEscapingNames(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "../escape", mode: 0o644, data: "escaped"},
		entry{name: "/abs", mode: 0o644, data: "absolute"},
		entry{name: "sub/../../escape", mode: 0o644, data: "escaped"},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"../escape leaves the archive directory",
		"/abs leaves the archive directory",
		"sub/../../escape leaves the archive directory",
	})
}

func TestCompareWrongMode(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o644)}

	data := buildArchive(t, entry{name: "umono", mode: 0o600, data: "binary"})

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"umono has mode 0600, the build has 0644",
	})
}

func TestCompareSetuidMode(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t, entry{name: "umono", mode: 0o4755, data: "binary"})

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"umono has mode 04755, the build has 0755",
	})
}

func TestCompareDuplicateEntry(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t,
		entry{name: "umono", mode: 0o755, data: "binary"},
		entry{name: "umono", mode: 0o755, data: "binary"},
	)

	checkProblems(t, Compare(bytes.NewReader(data), want), []string{
		"umono appears twice",
	})
}

func TestCompareNotGzip(t *testing.T) {
	problems := Compare(strings.NewReader("this is not a gzip stream"), nil)

	if len(problems) != 1 {
		t.Fatalf("Compare returned %q, want one problem", problems)
	}
	if !strings.HasPrefix(problems[0], "is not a valid tar.gz: ") {
		t.Errorf("Compare returned %q, want it to report an invalid tar.gz", problems[0])
	}
}

func TestCompareUnpackLimit(t *testing.T) {
	want := map[string]File{"umono": FileOf([]byte("binary"), 0o755)}

	data := buildArchive(t, entry{name: "umono", mode: 0o755, data: "binary"})

	problems := compare(bytes.NewReader(data), want, 16)
	checkProblems(t, problems, []string{"unpacks to more than 16 bytes"})

	problems = compare(bytes.NewReader(data), want, 1<<20)
	if len(problems) != 0 {
		t.Errorf("compare returned %q, want no problem", problems)
	}
}

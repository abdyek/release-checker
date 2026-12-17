// Package archive compares the contents of a release archive with the files
// of a build.
//
// A release archive is a tar.gz file that comes from an untrusted source: it
// may hold entries that are not regular files, entries whose names leave the
// directory the archive would be unpacked into, entries that are not part of
// the build and more data than expected. The archive is never unpacked and
// nothing is ever written to disk: it is read as a stream and only the names
// of its entries, the kind of each entry, its permissions and its contents
// are compared with the build.
//
// Timestamps, owners and the gzip and tar framings are not compared: they
// carry no information about the build.
package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// File describes a regular file of a build: its permissions, its size and
// the SHA-256 digest of its contents.
type File struct {
	// Mode holds the permission bits of the file, such as 0o644 or 0o755.
	//
	// Only the permission bits are expected: an archive entry that holds
	// setuid, setgid or sticky bits differs from the build.
	Mode fs.FileMode
	// Size is the size of the file in bytes.
	Size int64
	// SHA256 is the SHA-256 digest of the contents of the file.
	SHA256 [32]byte
}

// FileOf returns the File that describes the regular file with the given
// contents and the given permissions.
func FileOf(data []byte, mode fs.FileMode) File {
	return File{
		Mode:   mode,
		Size:   int64(len(data)),
		SHA256: sha256.Sum256(data),
	}
}

// UnpackLimit is the maximum number of bytes that Compare reads out of the
// gzip stream of an archive.
const UnpackLimit = 1 << 30

// Compare reads the archive in r as a gzip stream and then as a tar archive
// and compares it with the files of the build described by want.
//
// The returned slice holds one problem per difference found between the
// archive and the build, in the order the problems were found in. The files
// that the build holds and the archive does not are reported last, sorted by
// name. Compare returns nil when the archive holds exactly the files of the
// build.
//
// The archive is never unpacked and at most UnpackLimit bytes are read out of
// its gzip stream.
func Compare(r io.Reader, want map[string]File) []string {
	return compare(r, want, UnpackLimit)
}

// compare compares the archive in r with the files of the build, reading at
// most limit bytes out of the gzip stream of the archive.
func compare(r io.Reader, build map[string]File, limit int64) []string {
	var problems []string

	gz, err := gzip.NewReader(r)
	if err != nil {
		return []string{fmt.Sprintf("is not a valid tar.gz: %v", err)}
	}
	defer gz.Close()

	tarReader := tar.NewReader(&counter{r: gz, limit: limit})

	seen := make(map[string]bool, len(build))

	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return append(problems, problemOf(err, limit))
		}

		name := header.Name

		if escapes(name) {
			problems = append(problems, fmt.Sprintf("%s leaves the archive directory", name))
			continue
		}

		if header.Typeflag != tar.TypeReg {
			problems = append(problems, fmt.Sprintf("%s is a %s, not a regular file", name, kindOf(header)))
			continue
		}

		if seen[name] {
			problems = append(problems, fmt.Sprintf("%s appears twice", name))
			continue
		}
		seen[name] = true

		file, ok := build[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s is not in the build", name))
			continue
		}

		digest := sha256.New()
		size, err := io.Copy(digest, tarReader)
		if err != nil {
			return append(problems, problemOf(err, limit))
		}

		got := header.Mode & 0o7777
		want := int64(file.Mode.Perm())
		if got != want {
			problems = append(problems, fmt.Sprintf("%s has mode %#o, the build has %#o", name, got, want))
		}
		if size != file.Size || !bytes.Equal(digest.Sum(nil), file.SHA256[:]) {
			problems = append(problems, fmt.Sprintf("%s differs from the build", name))
		}
	}

	missing := make([]string, 0, len(build))
	for name := range build {
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)

	for _, name := range missing {
		problems = append(problems, fmt.Sprintf("%s is missing", name))
	}

	return problems
}

// problemOf describes the error that stopped the reading of an archive.
func problemOf(err error, limit int64) string {
	if errors.Is(err, errUnpackLimit) {
		return fmt.Sprintf("unpacks to more than %d bytes", limit)
	}
	return fmt.Sprintf("is not a valid tar.gz: %v", err)
}

// kindOf returns the kind of the entry of a tar archive, as it is reported
// to the caller.
func kindOf(header *tar.Header) string {
	switch header.Typeflag {
	case tar.TypeSymlink:
		return "symlink"
	case tar.TypeLink:
		return "hard link"
	case tar.TypeDir:
		return "directory"
	default:
		return "special file"
	}
}

// escapes reports whether the name of an entry leaves the directory the
// archive would be unpacked into.
func escapes(name string) bool {
	if path.IsAbs(name) {
		return true
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return true
	}
	for _, element := range strings.Split(name, "/") {
		if element == ".." {
			return true
		}
	}
	return false
}

// errUnpackLimit is the error returned by the counter when the gzip stream
// of an archive holds more bytes than allowed.
var errUnpackLimit = errors.New("over the unpack limit")

// counter reads from a reader and counts the bytes it returns. It fails with
// errUnpackLimit once more than limit bytes have been read.
type counter struct {
	r     io.Reader
	count int64
	limit int64
}

// Read reads from the underlying reader and counts the bytes it returns.
func (c *counter) Read(p []byte) (int, error) {
	if c.count > c.limit {
		return 0, errUnpackLimit
	}
	if remaining := c.limit + 1 - c.count; int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := c.r.Read(p)
	c.count += int64(n)
	if c.count > c.limit {
		return 0, errUnpackLimit
	}
	return n, err
}

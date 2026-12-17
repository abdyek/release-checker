package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/umono-cms/release-checker/internal/product"
)

// digestLength is the number of hexadecimal digits of a SHA-256 digest.
const digestLength = 64

// parseChecksums parses the content of a checksums file, in the format
// produced by sha256sum and GoReleaser: one line per file, made of the
// hexadecimal SHA-256 digest of the file, two spaces and the name of the
// file.
//
// The content must not be empty and must end with a newline. Every line must
// hold a digest and a file name that has no space and no file may have two
// lines.
//
// The returned map holds the digest of every file of the checksums file,
// indexed by file name.
func parseChecksums(data []byte) (map[string]string, error) {
	if len(data) == 0 {
		return nil, errors.New("is empty")
	}
	if data[len(data)-1] != '\n' {
		return nil, errors.New("does not end with a newline")
	}

	lines := strings.Split(string(data[:len(data)-1]), "\n")
	sums := make(map[string]string, len(lines))
	for i, line := range lines {
		sum, name, ok := parseChecksumLine(line)
		if !ok {
			return nil, fmt.Errorf("line %d is not a checksum line", i+1)
		}
		if _, ok := sums[name]; ok {
			return nil, fmt.Errorf("has two lines for %s", name)
		}
		sums[name] = sum
	}
	return sums, nil
}

// parseChecksumLine parses a single line of a checksums file and returns the
// digest and the file name it holds. It reports whether the line is a
// checksum line.
func parseChecksumLine(line string) (string, string, bool) {
	if len(line) < digestLength+3 {
		return "", "", false
	}

	sum := line[:digestLength]
	for _, c := range sum {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", "", false
		}
	}

	if line[digestLength:digestLength+2] != "  " {
		return "", "", false
	}

	name := line[digestLength+2:]
	for _, c := range name {
		if unicode.IsSpace(c) {
			return "", "", false
		}
	}

	return sum, name, true
}

// checkChecksums checks the checksums file of a release against the files of
// the release and reports the problems that were found.
//
// The contents map holds the content of every file of the release that was
// read and the bySubject map holds the result of every file of the release.
func checkChecksums(p product.Product, tag string, contents map[string][]byte, bySubject map[string]*Result) {
	checksums := bySubject[product.ChecksumsFile]
	if checksums == nil {
		return
	}

	checksummed := p.Checksummed(tag)
	isChecksummed := make(map[string]bool, len(checksummed))
	for _, name := range checksummed {
		isChecksummed[name] = true
	}

	data, ok := contents[product.ChecksumsFile]
	if !ok {
		checksumsCannotBeChecked(checksummed, contents, bySubject)
		return
	}

	sums, err := parseChecksums(data)
	if err != nil {
		checksums.Problems = append(checksums.Problems, err.Error())
		checksumsCannotBeChecked(checksummed, contents, bySubject)
		return
	}

	for _, name := range checksummed {
		line, ok := sums[name]
		if !ok {
			checksums.Problems = append(checksums.Problems, fmt.Sprintf("has no line for %s", name))
			if result := bySubject[name]; result != nil {
				result.Problems = append(result.Problems, "has no line in checksums.txt")
			}
			continue
		}

		content, ok := contents[name]
		if !ok {
			continue
		}
		if hexDigest(content) != line {
			if result := bySubject[name]; result != nil {
				result.Problems = append(result.Problems, "does not match its line in checksums.txt")
			}
		}
	}

	extra := []string{}
	for name := range sums {
		if !isChecksummed[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)

	for _, name := range extra {
		checksums.Problems = append(checksums.Problems,
			fmt.Sprintf("has a line for %s, which is not a file of the release", name))
	}

	if checksums.OK() {
		checksums.Note = fmt.Sprintf("%d lines", len(sums))
	}

	for _, name := range checksummed {
		result := bySubject[name]
		if result == nil || !result.OK() {
			continue
		}
		content, ok := contents[name]
		if !ok {
			continue
		}
		result.Note = "sha256 " + hexDigest(content)
	}
}

// checksumsCannotBeChecked reports that the files of the release cannot be
// checked against the checksums file.
func checksumsCannotBeChecked(checksummed []string, contents map[string][]byte, bySubject map[string]*Result) {
	for _, name := range checksummed {
		if _, ok := contents[name]; !ok {
			continue
		}
		result := bySubject[name]
		if result == nil {
			continue
		}
		result.Problems = append(result.Problems, "cannot be checked: checksums.txt is missing or invalid")
	}
}

// hexDigest returns the hexadecimal SHA-256 digest of the given content.
func hexDigest(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

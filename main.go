// Command release-checker checks the draft of a release.
//
// The tool checks the draft of a release of Umono or of its CLI and never
// signs it: it holds no secret key, signs nothing and publishes nothing.
//
// The check command downloads the draft, makes the checks of the verify
// command except the signature, rebuilds the tag in a clean clone and
// compares the inside of the archives with the build. Only when everything
// matches it writes the checksums file and shows the minisign command that
// signs it.
//
// The verify command checks the release itself, the files the product
// publishes for the tag, the checksums file, the version in umono.json and
// the signature of the checksums file, which is checked with the release key
// embedded in github.com/umono-cms/trust.
//
// Without the -dir flag, the draft is downloaded with the GitHub CLI, gh.
// With it, the draft is read from the given directory, which holds
// release.json and an assets directory.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/umono-cms/release-checker/internal/archive"
	"github.com/umono-cms/release-checker/internal/build"
	"github.com/umono-cms/release-checker/internal/fetch"
	"github.com/umono-cms/release-checker/internal/product"
	"github.com/umono-cms/release-checker/internal/verify"
	"github.com/umono-cms/trust"
)

// usage is the lines printed when the command line is not understood.
const usage = `release-checker check [-out DIR] PRODUCT TAG
release-checker verify [-dir DIR] PRODUCT TAG`

// drafter downloads the draft of a release into a directory.
//
// The fetcher of the fetch package satisfies this interface.
type drafter interface {
	Draft(ctx context.Context, p product.Product, tag, dir string) error
}

// builder rebuilds the release of a product at a tag into a directory.
//
// The builder of the build package, wrapped in a specBuilder, satisfies this
// interface.
type builder interface {
	Build(ctx context.Context, p product.Product, tag, dir string) (build.Result, error)
}

// specBuilder rebuilds a release the way the product builds it.
type specBuilder struct{}

// Build rebuilds the release of the given product at the given tag into the
// given directory and returns the files the archives of the release must
// hold.
func (specBuilder) Build(ctx context.Context, p product.Product, tag, dir string) (build.Result, error) {
	return build.Build(ctx, build.For(p), tag, dir)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, fetch.Fetcher{GH: "gh"}, specBuilder{}))
}

// run checks the draft of a release and returns the exit code of the command.
//
// The command line is "check [-out DIR] PRODUCT TAG" or "verify [-dir DIR]
// PRODUCT TAG". The check command downloads the draft into a temporary
// directory, checks it, rebuilds the tag and compares the archives of the
// draft with the build. The verify command checks the draft, or the release
// when the -dir flag names the directory that holds it.
//
// The code is 0 when the check passed, 1 when the check failed and 2 when the
// command line was not understood, gh failed, the build failed or the
// temporary directory could not be created.
func run(args []string, out io.Writer, f drafter, b builder) int {
	if len(args) == 0 {
		fmt.Fprintln(out, usage)
		return 2
	}

	switch args[0] {
	case "check":
		return runCheck(args, out, f, b)
	case "verify":
		return runVerify(args, out, f)
	default:
		fmt.Fprintln(out, usage)
		return 2
	}
}

// runVerify checks the release or the draft of a release and returns the exit
// code of the command.
//
// The command line is "verify [-dir DIR] PRODUCT TAG". The draft is
// downloaded into a temporary directory, unless the -dir flag names the
// directory that holds it. Every result of the check is printed, followed by
// a line that tells whether the draft can be published.
//
// The code is 0 when the draft can be published, 1 when the check failed and
// 2 when the command line was not understood, gh failed or the temporary
// directory could not be created.
func runVerify(args []string, out io.Writer, f drafter) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(out)
	dir := fs.String("dir", "", "the directory that holds the draft of the release")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	rest := fs.Args()
	if len(rest) != 2 {
		fmt.Fprintln(out, usage)
		return 2
	}

	p, err := product.Lookup(rest[0])
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}

	tag := rest[1]
	if !product.ValidTag(tag) {
		fmt.Fprintf(out, "tag %q is not vMAJOR.MINOR.PATCH\n", tag)
		return 2
	}

	directory := *dir
	if directory == "" {
		tmp, err := os.MkdirTemp("", "release-checker-")
		if err != nil {
			fmt.Fprintln(out, err)
			return 2
		}
		defer func() { _ = os.RemoveAll(tmp) }()

		if err := f.Draft(context.Background(), p, tag, tmp); err != nil {
			fmt.Fprintln(out, err)
			return 2
		}

		directory = tmp
	}

	report := verify.Draft(p, tag, directory, trust.Release())
	for _, result := range report.Results {
		fmt.Fprintln(out, result.String())
	}

	if report.OK() {
		fmt.Fprintf(out, "ready: the draft of %s can be published\n", p.Ref(tag))
		return 0
	}

	fmt.Fprintf(out, "not ready: %d of %d results failed\n", report.Failed(), len(report.Results))
	return 1
}

// runCheck checks the draft of a release, rebuilds it and writes the
// checksums file when everything matches, and returns the exit code of the
// command.
//
// The command line is "check [-out DIR] PRODUCT TAG". The draft is
// downloaded into a temporary directory and checked, without the signature.
// When the draft passes the check, the tag is rebuilt in a clean clone and
// the inside of the archives of the draft is compared with the build.
//
// The code is 0 when everything matched and the checksums file was written, 1
// when the check failed and 2 when the command line was not understood, gh
// failed, the build failed or the temporary directory could not be created.
func runCheck(args []string, out io.Writer, f drafter, b builder) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(out)
	outDir := fs.String("out", "", "the directory that holds the checksums file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	rest := fs.Args()
	if len(rest) != 2 {
		fmt.Fprintln(out, usage)
		return 2
	}

	p, err := product.Lookup(rest[0])
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}

	tag := rest[1]
	if !product.ValidTag(tag) {
		fmt.Fprintf(out, "tag %q is not vMAJOR.MINOR.PATCH\n", tag)
		return 2
	}

	directory := *outDir
	if directory == "" {
		directory = p.Name + "-" + tag
	}

	checksums := filepath.Join(directory, product.ChecksumsFile)
	if _, err := os.Lstat(checksums); err == nil {
		fmt.Fprintf(out, "%s already exists; remove it before checking again\n", checksums)
		return 2
	}

	work, err := os.MkdirTemp("", "release-checker-")
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}
	defer func() { _ = os.RemoveAll(work) }()

	draftDir := filepath.Join(work, "draft")
	if err := f.Draft(context.Background(), p, tag, draftDir); err != nil {
		fmt.Fprintln(out, err)
		return 2
	}

	report, contents := verify.Unsigned(p, tag, draftDir)

	results := []verify.Result{}
	results = append(results, report.Results...)

	if report.OK() {
		buildDir := filepath.Join(work, "build")
		if err := os.MkdirAll(buildDir, 0o755); err != nil {
			fmt.Fprintln(out, err)
			return 2
		}

		built, err := b.Build(context.Background(), p, tag, buildDir)
		if err != nil {
			fmt.Fprintf(out, "build: %s\n", err.Error())
			return 2
		}

		for i, name := range p.Archives(tag) {
			result := verify.Result{Subject: "inside " + name, Note: "same as the build"}
			if i >= len(built.Archives) {
				result.Note = ""
				result.Problems = []string{"not compared: the build has no such archive"}
			} else {
				result.Problems = archive.Compare(bytes.NewReader(contents[name]), built.Archives[i])
			}
			results = append(results, result)
		}

		if p.HasManifest {
			result := verify.Result{Subject: product.ManifestFile + " at the tag"}
			if bytes.Equal(contents[product.ManifestFile], built.Files[product.ManifestFile]) {
				result.Note = "same as the draft"
			} else {
				result.Problems = []string{"differs from the draft"}
			}
			results = append(results, result)
		}
	} else {
		results = append(results, verify.Result{
			Subject:  "build",
			Problems: []string{"not compared: the draft breaks the rules above"},
		})
	}

	failed := 0
	for _, result := range results {
		fmt.Fprintln(out, result.String())
		if !result.OK() {
			failed++
		}
	}

	if failed > 0 {
		fmt.Fprintf(out, "cannot be signed: %d of %d results failed; checksums.txt was not written\n", failed, len(results))
		return 1
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		fmt.Fprintln(out, err)
		return 2
	}
	if err := os.WriteFile(checksums, contents[product.ChecksumsFile], 0o644); err != nil {
		fmt.Fprintln(out, err)
		return 2
	}

	abs, err := filepath.Abs(checksums)
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}

	fmt.Fprintf(out, "can be signed: %s\n", p.Ref(tag))
	fmt.Fprintf(out, "wrote %s\n", abs)
	fmt.Fprintln(out, "sign it with the release key:")
	fmt.Fprintf(out, "  minisign -S -m %s -t %s\n", q(abs), q("release "+p.Ref(tag)))
	fmt.Fprintln(out, "then upload the signature and verify the draft:")
	fmt.Fprintf(out, "  gh release upload %s %s -R %s\n", tag, q(abs+".minisig"), p.Repo)
	fmt.Fprintf(out, "  release-checker verify %s %s\n", p.Name, tag)

	return 0
}

// q quotes the given string for the shell: it wraps it in single quotes and
// escapes the single quotes it holds.
func q(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

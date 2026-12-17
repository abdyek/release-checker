// Command release-checker checks the draft of a release.
//
// The tool checks the draft of a release of Umono or of its CLI and never
// signs it: it holds no secret key, signs nothing and publishes nothing.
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
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/umono-cms/release-checker/internal/fetch"
	"github.com/umono-cms/release-checker/internal/product"
	"github.com/umono-cms/release-checker/internal/verify"
	"github.com/umono-cms/trust"
)

// usage is the line printed when the command line is not understood.
const usage = "release-checker verify [-dir DIR] PRODUCT TAG"

// drafter downloads the draft of a release into a directory.
//
// The fetcher of the fetch package satisfies this interface.
type drafter interface {
	Draft(ctx context.Context, p product.Product, tag, dir string) error
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, fetch.Fetcher{GH: "gh"}))
}

// run checks the draft of a release and returns the exit code of the command.
//
// The command line is "verify [-dir DIR] PRODUCT TAG". The draft is
// downloaded into a temporary directory, unless the -dir flag names the
// directory that holds it. Every result of the check is printed, followed by
// a line that tells whether the draft can be published.
//
// The code is 0 when the draft can be published, 1 when the check failed and
// 2 when the command line was not understood, gh failed or the temporary
// directory could not be created.
func run(args []string, out io.Writer, f drafter) int {
	if len(args) == 0 || args[0] != "verify" {
		fmt.Fprintln(out, usage)
		return 2
	}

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

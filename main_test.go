package main

import (
	"context"
	"strings"
	"testing"

	"github.com/umono-cms/release-checker/internal/product"
)

// fakeDrafter records whether it was called and writes nothing.
type fakeDrafter struct {
	// called reports whether Draft was called.
	called bool
}

// Draft records the call and writes nothing.
func (f *fakeDrafter) Draft(ctx context.Context, p product.Product, tag, dir string) error {
	f.called = true
	return nil
}

func TestRunUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no arguments", args: nil},
		{name: "unknown command", args: []string{"check"}},
		{name: "missing tag", args: []string{"verify", "umono"}},
		{name: "unknown product", args: []string{"verify", "docs", "v0.11.0"}},
		{name: "invalid tag", args: []string{"verify", "umono", "v0.11"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeDrafter{}
			var out strings.Builder

			if got := run(tt.args, &out, f); got != 2 {
				t.Errorf("run returned %d, want 2", got)
			}
			if f.called {
				t.Error("the drafter was called, want it not to be")
			}
		})
	}
}

func TestRunDownloadsTheDraft(t *testing.T) {
	f := &fakeDrafter{}
	var out strings.Builder

	if got := run([]string{"verify", "umono", "v0.11.0"}, &out, f); got != 1 {
		t.Errorf("run returned %d, want 1", got)
	}
	if !f.called {
		t.Error("the drafter was not called, want it to be called")
	}
}

func TestRunWithDir(t *testing.T) {
	f := &fakeDrafter{}
	var out strings.Builder

	args := []string{"verify", "-dir", t.TempDir(), "umono", "v0.11.0"}
	if got := run(args, &out, f); got != 1 {
		t.Errorf("run returned %d, want 1", got)
	}
	if f.called {
		t.Error("the drafter was called, want it not to be")
	}

	found := false
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasPrefix(line, "FAIL  release") {
			found = true
		}
	}
	if !found {
		t.Errorf("output = %q, want a line that starts with %q", out.String(), "FAIL  release")
	}
}

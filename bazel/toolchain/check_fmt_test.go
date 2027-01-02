package main

import (
	"path/filepath"
	"testing"
)

// TestGoFilesFormatted is the in-Bazel replacement for the former CI
// check-fmt step (a cached standalone toolchain binary run over the
// checkout). As a test it rides the existing bazel test //...
// invocation: formatting is a pure function of the source inputs, so
// Bazel result caching is correct here, and the marginal cost is
// near zero once the test step analysis is paid.
//
// The inputs are the //:go_sources filegroup (every .go file in the
// repo), materialized in runfiles at workspace-relative paths. The
// test working directory is this package runfiles dir, so the repo
// root is two levels up; under bazel test only the declared data
// files exist below it, and under plain go test the same relative
// walk reaches the real checkout. Only the Go source roots are
// walked: runfiles also contains external/ trees that must never be
// format-checked.
func TestGoFilesFormatted(t *testing.T) {
	root := filepath.Join("..", "..")
	dirs := []string{
		filepath.Join(root, "apps"),
		filepath.Join(root, "libs"),
		filepath.Join(root, "bazel"),
	}

	count := 0
	for _, dir := range dirs {
		files, err := goFilesUnder(dir)
		if err != nil {
			t.Fatalf("scanning %s: %v", dir, err)
		}
		count += len(files)
	}
	if count == 0 {
		t.Fatal("found no .go files under apps/, libs/, bazel/; " +
			"the data files are missing and this test would pass vacuously")
	}

	if err := checkFmt(dirs); err != nil {
		t.Error(err)
	}
}

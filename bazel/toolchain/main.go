// Command toolchain runs small CI hygiene helpers. Run it with
// `bazel run`, which builds it with the registered rules_go toolchain:
//
//	bazel run //bazel/toolchain -- check-fmt <dir>   # gofmt -l equivalent; fails on hits
//
// check-fmt replaced the former host-gofmt CI step. It formats in-process
// with go/format, so it needs no GOROOT. In CI it runs as
// //bazel/toolchain:toolchain_test inside `bazel test //...` over the
// //:go_sources data files (check_fmt_test.go), not as a standalone
// binary step. (The former sdk-bin subcommand, which printed Bazel's
// downloaded SDK bin dir for the govulncheck step, was deleted when CI
// switched that step to setup-go at the MODULE.bazel-pinned version.)
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: toolchain <check-fmt dir...>")
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "check-fmt":
		err = checkFmt(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// checkFmt lists Go files needing gofmt formatting. It formats each file
// in-process with go/format — the same printer gofmt uses — instead of
// shelling out to the SDK's gofmt binary, so the helper needs no GOROOT.
// Directories are explicit arguments — under `bazel run` the working copy
// is Bazel's execroot, which mirrors only the parts of the checkout this
// invocation's action graph needs, so scanning it would silently check a
// fraction of the repo. CI instead runs this via the toolchain_test
// target over the declared //:go_sources data files, which materialize
// exactly the intended set. Symlinked directories are not descended:
// generated/external trees hung into a scanned directory must never be
// format-checked (symlinked files are fine — see goFilesUnder).
func checkFmt(dirs []string) error {
	if len(dirs) == 0 {
		return fmt.Errorf("check-fmt needs at least one directory")
	}

	var unformatted []string
	for _, dir := range dirs {
		files, err := goFilesUnder(dir)
		if err != nil {
			return err
		}
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			formatted, err := format.Source(raw)
			if err != nil {
				return fmt.Errorf("formatting %s: %w", file, err)
			}
			if !bytes.Equal(formatted, raw) {
				unformatted = append(unformatted, file)
			}
		}
	}
	if len(unformatted) > 0 {
		return fmt.Errorf("the following files need gofmt:\n%s", strings.Join(unformatted, "\n"))
	}
	return nil
}

// skipDir is a set of directory basenames to skip during workspace walks.
// These are large non-Go trees that add no formatting signal but cost real
// wall time to traverse on CI (node_modules, .git). Keep this list short;
// Bazel's own output symlinks (bazel-*) are already excluded because
// filepath.WalkDir does not descend into symlinked directories.
var skipDir = map[string]bool{
	"node_modules": true,
	".git":         true,
}

// goFilesUnder returns every .go file beneath root. It skips well-known
// noise directories (node_modules, .git) and does not descend into
// symlinked directories, so generated/external trees stay out of the
// result whatever the caller points at. Symlinked .go *files* are
// included (when they resolve to a regular file): under `bazel test`
// the runfiles tree materializes every data file as a symlink, and
// skipping those would make the formatting test pass vacuously over
// zero files instead of checking the declared inputs.
func goFilesUnder(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if strings.HasSuffix(path, ".go") && isFile(path) {
				files = append(files, path)
			}
			return nil
		}
		if d.IsDir() {
			if skipDir[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scanning %s: %w", root, err)
	}
	return files, nil
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

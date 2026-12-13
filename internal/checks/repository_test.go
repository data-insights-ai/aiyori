// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/checks"
)

// openRoot opens the repository; every check reads through it, so none can
// read outside.
func openRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// Limits from AGENTS.md (Analysability).
var limits = []struct {
	suffix string
	lines  int
}{
	{"_test.go", 700},
	{".go", 400},
	{".test.ts", 700},
	{".test.tsx", 700},
	{".ts", 400},
	{".tsx", 400},
}

// untested are packages without logic of their own: the entry point that
// only calls internal/app, and the generated API.
var untested = []string{"cmd/aiyori", "internal/api"}

func sourceFiles(t *testing.T, root *os.Root, extensions ...string) []checks.SourceFile {
	t.Helper()
	files, err := checks.SourceFiles(root, extensions...)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no %v files found", extensions)
	}
	return files
}

func TestEverySourceFileDeclaresItsLicense(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go", ".ts", ".tsx", ".js", ".sh") {
		if f.Generated {
			continue
		}
		ok, err := checks.HasSPDXHeader(root, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Errorf("%s: no 'SPDX-License-Identifier: %s' in the first three lines", f.Path, checks.License)
		}
	}
}

func TestSourceFilesStaySmall(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go", ".ts", ".tsx") {
		if f.Generated {
			continue
		}
		limit := 0
		for _, l := range limits {
			if strings.HasSuffix(f.Path, l.suffix) {
				limit = l.lines
				break
			}
		}
		lines, err := checks.Lines(root, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if lines > limit {
			t.Errorf("%s: %d lines, the limit is %d; split it by concept", f.Path, lines, limit)
		}
	}
}

func TestEveryGoPackageHasTests(t *testing.T) {
	code, tested := map[string]bool{}, map[string]bool{}
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		dir := path.Dir(f.Path)
		switch {
		case strings.HasSuffix(f.Path, "_test.go"):
			tested[dir] = true
		case !f.Generated && !isFixture(dir): // generated code and fixtures are tested where they are used
			code[dir] = true
		}
	}
	for dir := range code {
		if !tested[dir] && !slices.Contains(untested, dir) {
			t.Errorf("%s has code but no test file", dir)
		}
	}
	for _, dir := range untested {
		if _, err := root.Stat(dir); err != nil {
			t.Errorf("untested lists %s, which does not exist: %v", dir, err)
		}
	}
}

// isFixture reports whether dir is a package of test fakes inside the
// package it fakes (<name>/<name>test, AGENTS.md); its tests are the
// tests that use it.
func isFixture(dir string) bool {
	base := path.Base(dir)
	return strings.HasPrefix(dir, "internal/") && base == path.Base(path.Dir(dir))+"test"
}

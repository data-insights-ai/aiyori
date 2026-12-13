// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"path"
	"strings"
	"testing"
)

// sqlc writes postgres/gen/<name>.sql.go from postgres/queries/<name>.sql
// but never deletes the output of a query file that is gone, so
// `make check-generated` cannot see such code; it compiles and keeps
// queries nobody can regenerate or review.
func TestGeneratedQueriesHaveTheirSource(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".sql.go") {
		dir, name := path.Split(f.Path)
		if path.Base(dir) != "gen" || path.Base(path.Dir(path.Clean(dir))) != "postgres" {
			continue
		}
		source := path.Join(dir, "..", "queries", strings.TrimSuffix(name, ".go"))
		if _, err := fs.Stat(root.FS(), source); err != nil {
			t.Errorf("%s has no source %s: generated code without a source is deleted (internal/checks/generated_test.go)", f.Path, source)
		}
	}
}

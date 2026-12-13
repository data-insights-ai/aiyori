// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/apidocs"
)

// The contract gives a page per tag, the schemas and the sidebar.
func TestRunWritesThePages(t *testing.T) {
	docs := t.TempDir()
	if err := run(docs); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"reference/api/chat.md", "reference/api/schemas.md", apidocs.SidebarPath("api")} {
		got, err := os.ReadFile(filepath.Join(docs, p))
		if err != nil || len(got) == 0 {
			t.Errorf("%s: %v", p, err)
		}
	}
}

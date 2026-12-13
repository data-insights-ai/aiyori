// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
)

// Every module's schema is emptied by a reset: a new module's set adds
// its schema to demoSchemas.
func TestTheDemoResetCoversEveryModule(t *testing.T) {
	for _, set := range migrations.Sets() {
		module, ok := strings.CutPrefix(set.Table, "public.")
		module, isModule := strings.CutSuffix(module, "_migrations")
		if !ok || !isModule || set.Vendor || strings.Contains(module, "_") || module == "database" {
			continue
		}
		if !slices.Contains(demoSchemas, module) {
			t.Errorf("a demo reset leaves the schema %s", module)
		}
	}
}

func TestTheDemoResetKeepsTheDirectoryAndRefusesRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := emptyDir(dir); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	for _, bad := range []string{"", "/", "relative"} {
		if err := emptyDir(bad); err == nil {
			t.Errorf("emptied %q", bad)
		}
	}
}

// The module's role needs the database and the public URL from the core.
func TestARoleNeedsTheDatabaseAndThePublicURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PUBLIC_URL", "")
	if _, _, err := commandCore(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("a role without a database: %v", err)
	}
}

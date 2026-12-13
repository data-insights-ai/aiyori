// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritesTheEventsOfTheTree(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	src := "package x\n\ntype EventType string\n\nconst Posted EventType = \"thing.posted\"\n\nconst kind = \"x.job\"\n"
	if err := os.WriteFile(filepath.Join(dir, "internal", "x", "events.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := write(dir, "out.ts"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "out.ts"))
	if err != nil || !strings.Contains(string(got), "'thing.posted'") || strings.Contains(string(got), "x.job") {
		t.Errorf("%s, %v", got, err)
	}
}

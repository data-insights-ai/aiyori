// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A recipe with a pipe fails when any command in the pipe fails, with the
// make on PATH: GNU Make 3.81 (macOS) ignores .SHELLFLAGS, so the
// Makefile's own settings are what holds it. The probe is a target read
// after the Makefile, so it runs with those settings and no other.
func TestAPipeInARecipeFailsWithAnyOfItsCommands(t *testing.T) {
	probe := filepath.Join(t.TempDir(), "probe.mk")
	if err := os.WriteFile(probe, []byte("pipefail-probe:\n\tfalse | true\npassing-probe:\n\ttrue | true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(target string) error {
		cmd := exec.CommandContext(t.Context(), "make", "-s", "-f", "Makefile", "-f", probe, target)
		cmd.Dir = filepath.Join("..", "..")
		return cmd.Run()
	}
	if err := run("passing-probe"); err != nil {
		t.Fatalf("a pipe whose commands all succeed failed: %v", err)
	}
	if run("pipefail-probe") == nil {
		t.Error("false | true passed: a failing command in a pipe goes unnoticed (Makefile: export SHELLOPTS := pipefail)")
	}
}

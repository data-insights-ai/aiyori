// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/gittest"
)

// The Claude Code hooks (.claude/hooks) act only on files of this
// repository and its worktrees. An edit in another repository, such as a
// stranger's pull request cloned to /tmp, must run nothing of it: its
// prettier, its Go tool module and its git hooks are its code
// (.claude/hooks/repo.mjs).
func TestTheHooksRunNothingOfAnotherRepository(t *testing.T) {
	hooks, err := filepath.Abs(filepath.Join("..", "..", ".claude", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	marker := filepath.Join(other, "ran")
	gittest.Run(t, other, "init", "-q")
	planted := "#!/bin/sh\ntouch " + marker + "\n"
	for _, f := range []struct{ path, content string }{
		{"web/node_modules/.bin/prettier", planted},
		{"tools/lint/go.mod", "module planted\n"},
		{"web/src/x.ts", "export const x = 1;\n"},
		{"main.go", "package main\n"},
		{"api/openapi.yaml", "openapi: 3.1.0\n"},
	} {
		path := filepath.Join(other, f.path)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"web/src/x.ts", "main.go"} {
		if code := runHook(t, hooks, "format.mjs", filepath.Join(other, file), other); code != 0 {
			t.Errorf("format.mjs on %s exited %d", file, code)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("format.mjs ran the other repository's prettier")
	}
	if code := runHook(t, hooks, "guard-generated.mjs", filepath.Join(other, "api/openapi.yaml"), other); code != 0 {
		t.Errorf("guard-generated.mjs judged another repository's file: exit %d", code)
	}
	// In this repository the guard holds, from a subfolder too.
	web, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if code := runHook(t, hooks, "guard-generated.mjs", "../api/openapi.yaml", web); code != 2 {
		t.Errorf("guard-generated.mjs let api/openapi.yaml be edited: exit %d", code)
	}
}

// runHook runs a hook as Claude Code does, with the tool input on stdin,
// and returns its exit code.
func runHook(t *testing.T, hooks, hook, file, cwd string) int {
	t.Helper()
	input, err := json.Marshal(map[string]any{"cwd": cwd, "tool_input": map[string]string{"file_path": file}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(hooks, hook))
	cmd.Dir = cwd
	cmd.Stdin = bytes.NewReader(input)
	if err := cmd.Run(); err != nil {
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
			return exit.ExitCode()
		}
		t.Fatal(err)
	}
	return 0
}

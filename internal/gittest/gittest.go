// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package gittest runs git in a test's own repository. A test may run
// inside a git operation (a hook, `git rebase --exec`), which exports
// GIT_DIR and its kin; git would then act on this repository instead of
// the test's, and `git init` would turn it bare. Commands from here drop
// those variables and ignore the user's and the system's git settings.
package gittest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// repositoryVars are the variables that point git at a repository other
// than the directory it runs in.
var repositoryVars = []string{
	"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_COMMON_DIR=",
	"GIT_OBJECT_DIRECTORY=", "GIT_ALTERNATE_OBJECT_DIRECTORIES=", "GIT_PREFIX=",
	"GIT_CONFIG_GLOBAL=", "GIT_CONFIG_NOSYSTEM=",
}

// Command is git with args, run in dir and on dir's repository only.
func Command(t testing.TB, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 -- tests name the git subcommands; nothing comes from outside
	cmd.Dir = dir
	cmd.Env = append(Env(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	return cmd
}

// Run runs Command and fails the test with git's output when it fails.
func Run(t testing.TB, dir string, args ...string) {
	t.Helper()
	if out, err := Command(t, dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Env is the process environment without the variables that point git at
// another repository, for a program under test that runs git itself.
func Env() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !pointsGit(kv) {
			env = append(env, kv)
		}
	}
	return env
}

func pointsGit(kv string) bool {
	for _, p := range repositoryVars {
		if strings.HasPrefix(kv, p) {
			return true
		}
	}
	return false
}

// Isolate drops the variables from the test process itself, for a package
// whose code under test runs git; call it from TestMain.
func Isolate() {
	for _, kv := range os.Environ() {
		if pointsGit(kv) {
			_ = os.Unsetenv(kv[:strings.IndexByte(kv, '=')])
		}
	}
}

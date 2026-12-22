// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// built holds each kustomize build of a test run once, by what buildKey
// says it reads: a build takes seconds, and most tests deploy the same
// overlay.
var built sync.Map // key → *build

type build struct {
	once sync.Once
	out  []byte
	err  error
	// stderr is kustomize's own message.
	stderr string
}

// kustomize is the output of the pinned kustomize for dir, called as
// deploy.sh and cluster.sh do.
func kustomize(t *testing.T, dir string) []byte {
	t.Helper()
	entry, _ := built.LoadOrStore(buildKey(t, dir), &build{})
	b := entry.(*build)
	b.once.Do(func() {
		visitInputs(t)
		cmd := exec.CommandContext(t.Context(), "go", "tool", "-modfile=../../tools/go.mod", "kustomize", "build",
			"--load-restrictor", "LoadRestrictionsNone", dir)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b.out, b.err = cmd.Output()
		b.stderr = stderr.String()
	})
	if b.err != nil {
		t.Fatalf("kustomize build %s: %v\n%s", dir, b.err, b.stderr)
	}
	return b.out
}

// buildKey names a build of this folder by its path, and a test's own
// overlay by its files' names and content, the same in every test that
// writes the same one.
func buildKey(t *testing.T, dir string) string {
	t.Helper()
	if !filepath.IsAbs(dir) {
		return dir
	}
	var key strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		key.WriteString(strings.TrimPrefix(path, dir) + "\x00" + string(content) + "\x00")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return key.String()
}

// goShim is go for the scripts: their one use of it, the pinned kustomize,
// answers from rendered/ beside it. Any other call fails.
const goShim = `for dir; do :; done
[ "$1 $3 $4 $5 $6 $#" = "tool kustomize build --load-restrictor LoadRestrictionsNone 7" ] || exit 2
case $2 in -modfile=*deploy/kubernetes/../../tools/go.mod) ;; *) exit 2 ;; esac
exec cat "${0%/*}/rendered/${dir##*/}"
`

// writeGoShim puts goShim into bin with the builds of dirs.
func writeGoShim(t *testing.T, bin string, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		writeTestFile(t, filepath.Join(bin, "rendered", filepath.Base(dir)), string(kustomize(t, dir)))
	}
	writeTestScript(t, filepath.Join(bin, "go"), goShim)
}

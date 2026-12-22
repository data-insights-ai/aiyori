// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// scripts holds each script the tests write once, by its content, and
// every host and every directory of tools gets a hard link to it. macOS
// examines an executable the first time it runs, which takes ten times as
// long as the script: a fresh copy for each host was most of this package's
// time. A script that needs a path of its test reads it from beside itself
// ("${0%/*}"), so its content is every test's.
var scripts struct {
	sync.Mutex
	dir string
}

func TestMain(m *testing.M) {
	flag.Parse()
	runMoreAtOnce()
	dir, err := os.MkdirTemp("", "aiyori-scripts-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	scripts.dir = dir
	status := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(status)
}

// runMoreAtOnce runs twice as many tests side by side as Go uses
// processors, unless -parallel says how many: a test here spends its time
// waiting for the scripts it started.
func runMoreAtOnce() {
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.parallel" })
	if !given {
		_ = flag.Set("test.parallel", strconv.Itoa(2*runtime.GOMAXPROCS(0)))
	}
}

// writeScript puts an executable with body at path, sh's unless body names
// another.
func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if !strings.HasPrefix(body, "#!") {
		body = "#!/bin/sh\n" + body
	}
	shared := sharedScript(t, body)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(shared, path); err != nil {
		t.Fatal(err)
	}
}

// sharedScript is the one file with body.
func sharedScript(t *testing.T, body string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	path := filepath.Join(scripts.dir, hex.EncodeToString(sum[:]))
	scripts.Lock()
	defer scripts.Unlock()
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := writeWhole(path, body, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeFile puts content at path, with the mode of the file there before. A
// script's link is replaced, never written through: its content is other
// tests' too.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(path, content, detach(t, path)); err != nil {
		t.Fatal(err)
	}
}

// writeWhole writes a file while no process starts: one that another test
// starts meanwhile would inherit the open file, and Linux runs no script
// that somebody still holds open for writing.
func writeWhole(path, content string, mode fs.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(content), mode)
}

// detach takes a script's link away and returns the mode of what is at
// path, 0600 where nothing is.
func detach(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		return 0o600
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink > 1 {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	return info.Mode().Perm()
}

// own gives path a file of its own in place of a script's link, for a test
// that changes its mode or group.
func own(t *testing.T, path string) {
	t.Helper()
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return
	}
	writeFile(t, path, readFile(t, path))
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package checks enforces the repository rules of AGENTS.md that no
// linter covers: license headers, file sizes, a test file in every
// package, the size of a package and the modules' boundaries (ADR 0018).
// The rules run as ordinary tests in `make test`.
package checks

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// skippedNames are directories that hold no source of ours wherever they are.
var skippedNames = map[string]bool{".git": true, "node_modules": true}

// skippedPaths are the directories tools write into (build output, test
// results, local state), by their path, so a source folder of the same name
// elsewhere is still checked.
var skippedPaths = map[string]bool{
	".worktrees": true, "build": true, "deploy/compose/.state": true,
	"web/dist": true, "web/dist-e2e": true, "web/test-results": true, "web/playwright-report": true,
	"docs/.vitepress/dist": true, "docs/.vitepress/cache": true, "docs/.vitepress/test-results": true,
}

// toolWritten are files a tool writes under a name it fixes (MSW's worker,
// from `msw init`).
var toolWritten = map[string]bool{"mockServiceWorker.js": true}

// SourceFile is a file the rules apply to, relative to the repository root.
type SourceFile struct {
	Path      string
	Generated bool
}

// SourceFiles lists the repository's own files with one of the extensions.
func SourceFiles(root *os.Root, extensions ...string) ([]SourceFile, error) {
	var files []SourceFile
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skippedNames[d.Name()] || skippedPaths[path] {
				return filepath.SkipDir
			}
			return nil
		}
		if !hasExtension(path, extensions) {
			return nil
		}
		generated, err := isGenerated(root, path)
		if err != nil {
			return err
		}
		files = append(files, SourceFile{Path: path, Generated: generated})
		return nil
	})
	return files, err
}

func hasExtension(path string, extensions []string) bool {
	for _, ext := range extensions {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

// isGenerated follows the Go convention (https://go.dev/s/generatedcode):
// a "Code generated ... DO NOT EDIT." line before the first statement.
// Generated files of other languages carry ".gen." in their name, or are
// written by a tool under a fixed name.
func isGenerated(root *os.Root, path string) (bool, error) {
	if name := filepath.Base(path); strings.Contains(name, ".gen.") || toolWritten[name] {
		return true, nil
	}
	f, err := root.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }() // read only: nothing to lose
	scanner := bufio.NewScanner(f)
	for range 20 {
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()
		if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
			return true, nil
		}
	}
	return false, scanner.Err()
}

// Lines counts the lines of a file.
func Lines(root *os.Root, path string) (int, error) {
	data, err := root.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strings.Count(string(data), "\n"), nil
}

// License is the SPDX expression of the license every source file of the
// repository declares (LICENSE). The PolyForm Internal Use License is not
// on the SPDX license list, so it is a LicenseRef. Changing the license
// changes it here and in every header.
const License = "LicenseRef-PolyForm-Internal-Use-1.0.0"

// HasSPDXHeader reports whether one of the first lines declares License.
func HasSPDXHeader(root *os.Root, path string) (bool, error) {
	f, err := root.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }() // read only: nothing to lose
	scanner := bufio.NewScanner(f)
	for range 3 {
		if !scanner.Scan() {
			break
		}
		if strings.Contains(scanner.Text(), "SPDX-License-Identifier: "+License) {
			return true, nil
		}
	}
	return false, scanner.Err()
}

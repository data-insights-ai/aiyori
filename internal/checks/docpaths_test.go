// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"bufio"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// codeSpan is a Markdown code span; a repository path is one of them.
var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// repoPath is a code span that reads as a path: segments of file-name
// characters with at least one slash, and no placeholder (<name>, *,
// {a,b}) or command line around it.
var repoPath = regexp.MustCompile(`^\.?[A-Za-z0-9_.@-]+(/[A-Za-z0-9_.@-]+)+/?$`)

// goIdentifier is a package path with one of its identifiers
// (internal/checks.License); the package is the path.
var goIdentifier = regexp.MustCompile(`\.[A-Z][A-Za-z0-9]*$`)

// pathRoots are the repository's top folders: a path starting with one
// of them names a file of the repository. web's own folders (src, e2e)
// are written relative to web in its pages.
var pathRoots = []string{"api", "cmd", "deploy", "dev", "docs", "homepage", "internal", "tasks", "tools", "web", ".claude", ".github", "src", "e2e"}

// mcpMethods are MCP's method names, which read like paths.
var mcpMethods = []string{"tools/list", "tools/call", "tasks/get", "tasks/result", "tasks/cancel", "tasks/list", "resources/read", "skills/list"}

// guides are the pages besides docs/ and the READMEs that name files.
var guides = []string{"AGENTS.md", "CONTRIBUTING.md", "deploy/OPERATIONS.md"}

// A page of the handbook, a README, a guide or a skill that names a file
// of the repository names one that is there, so a reader who follows it
// finds it and a move cannot leave the docs behind. Out of scope:
// Markdown links (the docs build fails on a dead one), spans with a
// placeholder or a glob (<name>, *), paths of other repositories (rho-kit,
// the design system), local files the root .gitignore lists, MCP method
// names, and paths outside a top folder of this repository.
func TestTheDocsNameFilesThatExist(t *testing.T) {
	root := openRoot(t)
	local := gitignored(t, root.FS())
	for _, f := range sourceFiles(t, root, ".md") {
		if !named(f.Path) {
			continue
		}
		body, err := fs.ReadFile(root.FS(), f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range codeSpan.FindAllStringSubmatch(string(body), -1) {
			p := goIdentifier.ReplaceAllString(strings.TrimPrefix(m[1], "./"), "")
			if !repoPath.MatchString(p) || !hasRoot(p) || slices.Contains(mcpMethods, p) || isLocal(local, p) {
				continue
			}
			if !exists(root.FS(), f.Path, p) {
				t.Errorf("%s names %s, which is not in the repository", f.Path, m[1])
			}
		}
	}
}

// named reports whether page is one the check reads.
func named(page string) bool {
	skill, _ := path.Match(".claude/skills/*/SKILL.md", page)
	return strings.HasPrefix(page, "docs/") || path.Base(page) == "README.md" || skill || slices.Contains(guides, page)
}

func hasRoot(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return slices.Contains(pathRoots, first)
}

// exists finds p from the repository's root, from web (src/…, e2e/…), or
// from the page's own folder and its internal/ (a module's README names
// its parts).
func exists(fsys fs.FS, page, p string) bool {
	p = strings.TrimSuffix(p, "/")
	dir := path.Dir(page)
	for _, candidate := range []string{p, path.Join("web", p), path.Join(dir, p), path.Join(dir, "internal", p)} {
		if _, err := fs.Stat(fsys, candidate); err == nil {
			return true
		}
	}
	return false
}

// gitignored are the root .gitignore's anchored entries: local files the
// tools write (deploy/compose/.state/, web/screenshots/), which the docs
// name but no clone has.
func gitignored(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	f, err := fsys.Open(".gitignore")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []string
	for s := bufio.NewScanner(f); s.Scan(); {
		if line := s.Text(); strings.HasPrefix(line, "/") {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(line, "/"), "/"))
		}
	}
	return out
}

func isLocal(local []string, p string) bool {
	p = strings.TrimSuffix(p, "/")
	return slices.ContainsFunc(local, func(l string) bool { return p == l || strings.HasPrefix(p, l+"/") })
}

// tableRow is a row of a README's "Path | Holds" table: its first cell.
var tableRow = regexp.MustCompile(`^\| ([^|]+) \|`)

// A README's "Path | Holds" table names its folder's parts relative to the
// README, so a part moved inside a core or a module shows up there too.
func TestEveryReadmeTableNamesItsFolder(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".md") {
		if path.Base(f.Path) != "README.md" {
			continue
		}
		body, err := fs.ReadFile(root.FS(), f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range tablePaths(string(body)) {
			if _, err := fs.Stat(root.FS(), path.Join(path.Dir(f.Path), strings.TrimSuffix(p, "/"))); err != nil {
				t.Errorf("%s: its table names %s, which is not in its folder", f.Path, p)
			}
		}
	}
}

// tablePaths are the code spans in the first cells of the "Path | Holds"
// table, without globs and placeholders.
func tablePaths(body string) []string {
	var out []string
	in := false
	for line := range strings.Lines(body) {
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "| Path | Holds |"):
			in = true
		case !strings.HasPrefix(line, "|"):
			in = false
		case in:
			out = append(out, cellPaths(line)...)
		}
	}
	return out
}

func cellPaths(row string) []string {
	m := tableRow.FindStringSubmatch(row)
	if m == nil {
		return nil
	}
	var out []string
	for _, span := range codeSpan.FindAllStringSubmatch(m[1], -1) {
		if p := span[1]; !strings.ContainsAny(p, "*<{ ") && !strings.HasPrefix(p, "-") {
			out = append(out, p)
		}
	}
	return out
}

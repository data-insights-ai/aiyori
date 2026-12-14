// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// SignaturesFile lists who signed the contributor license agreement
// (CONTRIBUTING.md, Contributor License Agreement), one "Name <email>"
// per line; "#" starts a comment.
const SignaturesFile = ".github/cla-signatures.txt"

var (
	signature = regexp.MustCompile(`^[^<>#]+ <([^<>\s]+@[^<>\s]+)>$`)
	signedOff = regexp.MustCompile(`(?m)^Signed-off-by: [^<>]+ <([^<>\s]+)>\s*$`)
)

// Signers reads the signatures file into the set of e-mail addresses that
// signed, in lower case.
func Signers(text string) (map[string]bool, error) {
	signers := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := signature.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: %q is not \"Name <email>\"", SignaturesFile, i+1, line)
		}
		signers[strings.ToLower(m[1])] = true
	}
	return signers, nil
}

// Dependabot is the author GitHub records on Dependabot's commits.
const Dependabot = "dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>"

// CheckSignedOff returns an error naming every commit that is not signed
// off (the Developer Certificate of Origin) by someone who
// signed the contributor license agreement. Dependabot's dependency
// updates are exempt (CONTRIBUTING.md): they carry no sign-off.
func CheckSignedOff(commits []Commit, signers map[string]bool) error {
	var errs []error
	for _, c := range commits {
		if !dependencyUpdate(c) && !signedOffBySigner(c.Text, signers) {
			errs = append(errs, fmt.Errorf("%.12s %q: no Signed-off-by of someone in %s", c.Hash, c.Subject(), SignaturesFile))
		}
	}
	return errors.Join(errs...)
}

func signedOffBySigner(text string, signers map[string]bool) bool {
	for _, m := range signedOff.FindAllStringSubmatch(text, -1) {
		if signers[strings.ToLower(m[1])] {
			return true
		}
	}
	return false
}

// dependencyUpdate reports a commit of Dependabot's that only updates
// dependencies. The author can be set by anyone, so the exemption rests on
// the change itself: a non-breaking build(deps), build(deps-dev) or ci
// subject, only the files its ecosystems in .github/dependabot.yml change,
// and in those other than a lock file only lines that differ from their
// old line in a version or digest (versionOnly). A version bump adds no
// work of the author's that the agreement would have to cover; anything
// else, a step, a script or a setting added under Dependabot's name or by
// hand on its branch, is signed off.
func dependencyUpdate(c Commit) bool {
	if c.Author != Dependabot || len(c.Files) == 0 {
		return false
	}
	msg, err := ParseText(c.Text)
	if err != nil || msg.Breaking {
		return false
	}
	switch {
	case msg.Type == "build" && (msg.Scope == "deps" || msg.Scope == "deps-dev"):
	case msg.Type == "ci" && msg.Scope == "":
	default:
		return false
	}
	for _, f := range c.Files {
		if !dependencyFile(f) {
			return false
		}
		if !lockFile(f) && !versionOnly(f, c.Patches[f]) {
			return false
		}
	}
	return true
}

// dependencyFiles are the files the ecosystems and directories of
// .github/dependabot.yml update; a new directory there adds its files
// here.
var dependencyFiles = map[string]bool{
	// gomod: /, /tools, /tools/lint
	"go.mod": true, "go.sum": true,
	"tools/go.mod": true, "tools/go.sum": true,
	"tools/lint/go.mod": true, "tools/lint/go.sum": true,
	// npm: /web, /docs, /tools/squawk (pnpm), /tools/corepack (npm)
	"web/package.json": true, "web/pnpm-lock.yaml": true,
	"docs/package.json": true, "docs/pnpm-lock.yaml": true,
	"tools/squawk/package.json": true, "tools/squawk/pnpm-lock.yaml": true,
	"tools/corepack/package.json": true, "tools/corepack/package-lock.json": true,
	// docker: /deploy, /deploy/web, /deploy/postgres
	"deploy/Dockerfile": true, "deploy/web/Dockerfile": true, "deploy/postgres/Dockerfile": true,
	// docker-compose: /deploy/compose
	"deploy/compose/compose.yaml": true,
}

func dependencyFile(name string) bool {
	if dependencyFiles[name] {
		return true
	}
	return workflow(name)
}

// workflow reports a workflow of /, which github-actions updates.
func workflow(name string) bool {
	ok, err := path.Match(".github/workflows/*.yml", name)
	return err == nil && ok
}

// lockFile reports a file only the package managers write: checksums and
// resolved versions, which a person reviews by the manifest beside it.
func lockFile(name string) bool {
	switch path.Base(name) {
	case "go.sum", "pnpm-lock.yaml", "package-lock.json":
		return true
	}
	return false
}

var (
	// versionToken is what a dependency update changes in a line: an
	// image's sha256 digest, a package manager's sha512 hash, an action's
	// commit, a version (1.2.3, v1.2.3-alpine, 12.18.0+sha512.…, go1.27.5)
	// or an action's major tag (v6).
	versionToken = regexp.MustCompile(`sha256:[0-9a-f]{64}|sha512[.:][0-9A-Za-z+/=]+|\b[0-9a-f]{40}\b|` +
		`v?\d+(?:\.\d+)+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z.-]+)?|\bv\d+\b`)
	// The lines Dependabot changes in a file whose other lines are code:
	// a Dockerfile's base images, compose.yaml's images and the actions
	// of a workflow.
	dockerImage  = regexp.MustCompile(`(?i)^\s*(from\s|copy\s.*--from=)`)
	composeImage = regexp.MustCompile(`^\s*image:\s`)
	actionUse    = regexp.MustCompile(`^\s*(-\s+)?uses:\s`)
	anyLine      = regexp.MustCompile(``)
	// goRequire is a line of go.mod's requirements, which Dependabot adds
	// and removes with go.sum: a module and its version, or the block
	// around them. A replace (=>) or a tool is none.
	goRequire = regexp.MustCompile(`^\s*(require\s+)?[^\s()=>]+\s+v\d\S*(\s+//\s*indirect)?\s*$|^\s*require\s*\(\s*$|^\s*\)\s*$`)
)

// versionOnly reports a patch (git diff -U0) of file whose every changed
// line, in Dependabot's lines of the file, differs from the old line it
// replaces only in its version tokens, and that adds or removes no line
// but go.mod's requirements. A patch with anything but hunks (a new,
// deleted or binary file, a mode) or none at all is no update.
func versionOnly(file, patch string) bool {
	hunks, ok := parsePatch(patch)
	if !ok || len(hunks) == 0 {
		return false
	}
	lines := anyLine
	switch {
	case path.Base(file) == "Dockerfile":
		lines = dockerImage
	case path.Base(file) == "compose.yaml":
		lines = composeImage
	case workflow(file):
		lines = actionUse
	}
	for _, h := range hunks {
		if path.Base(file) == "go.mod" {
			h.removed, h.added = slices.DeleteFunc(h.removed, goRequire.MatchString), slices.DeleteFunc(h.added, goRequire.MatchString)
		}
		// Dependabot replaces each line in place.
		if len(h.removed) != len(h.added) {
			return false
		}
		for i, old := range h.removed {
			if !lines.MatchString(old) || !lines.MatchString(h.added[i]) ||
				versionToken.ReplaceAllString(old, "\x00") != versionToken.ReplaceAllString(h.added[i], "\x00") {
				return false
			}
		}
	}
	return true
}

// hunk is one change of a patch: the lines it removes and those it adds.
type hunk struct{ removed, added []string }

// parsePatch reads a patch of one file without context lines; it is not
// one (ok false) when its header holds more than the file's names and
// blobs, or a hunk more than removed and added lines.
func parsePatch(patch string) (hunks []hunk, ok bool) {
	header := []string{"diff --git ", "index ", "--- ", "+++ "}
	for line := range strings.SplitSeq(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			hunks = append(hunks, hunk{})
		case len(hunks) == 0:
			if !slices.ContainsFunc(header, func(p string) bool { return strings.HasPrefix(line, p) }) {
				return nil, false
			}
		case strings.HasPrefix(line, "-"):
			hunks[len(hunks)-1].removed = append(hunks[len(hunks)-1].removed, line[1:])
		case strings.HasPrefix(line, "+"):
			hunks[len(hunks)-1].added = append(hunks[len(hunks)-1].added, line[1:])
		case strings.HasPrefix(line, `\`), line == "":
			// "\ No newline at end of file", the patch's last newline
		default:
			return nil, false
		}
	}
	return hunks, true
}

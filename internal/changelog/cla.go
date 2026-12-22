// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"
	"reflect"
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
// the change itself: a non-breaking build or chore (deps, deps-dev) or ci subject
// (a security update has no prefix of its group: Dependabot picks one from
// the history), only the files its ecosystems in .github/dependabot.yml change,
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
	case (msg.Type == "build" || msg.Type == "chore") && (msg.Scope == "deps" || msg.Scope == "deps-dev"):
	case msg.Type == "ci" && msg.Scope == "":
	default:
		return false
	}
	return !slices.ContainsFunc(c.Files, func(f string) bool { return !updates(c, f) })
}

// updates reports a file of c that Dependabot's ecosystems write, changed
// in versions alone: a lock file whole, a package.json in its
// dependencies, any other in the lines versionOnly allows.
func updates(c Commit, f string) bool {
	switch {
	case !dependencyFile(f):
		return false
	case lockFile(f):
		return true
	case path.Base(f) == "package.json" && !dependenciesOnly(c.Manifests[f]):
		return false
	}
	return versionOnly(f, c.Patches[f])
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
	// docker: the Kubernetes manifests with images of others
	"deploy/kubernetes/base/alertmanager.yaml": true, "deploy/kubernetes/base/exporters.yaml": true,
	"deploy/kubernetes/base/prometheus.yaml": true, "deploy/kubernetes/base/sandbox.yaml": true,
	"deploy/kubernetes/components/redis/redis.yaml":       true,
	"deploy/kubernetes/components/tracing/collector.yaml": true,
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
	// a Dockerfile's base images, the images of compose.yaml and of the
	// Kubernetes manifests, and the actions of a workflow.
	dockerImage  = regexp.MustCompile(`(?i)^\s*(from\s|copy\s.*--from=)`)
	composeImage = regexp.MustCompile(`^\s*image:\s`)
	actionUse    = regexp.MustCompile(`^\s*(-\s+)?uses:\s`)
	// npmEntry is a package.json line Dependabot changes: a name and a
	// value without whitespace, which no command is (dependenciesOnly
	// checks its section).
	npmEntry = regexp.MustCompile(`^\s*"[^"]+":\s*"[^\s"]*",?\s*$`)
	anyLine  = regexp.MustCompile(``)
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
	case path.Base(file) == "compose.yaml", strings.HasPrefix(file, "deploy/kubernetes/"):
		lines = composeImage
	case workflow(file):
		lines = actionUse
	case path.Base(file) == "package.json":
		lines = npmEntry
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

// npmSections are the parts of a package.json Dependabot updates: the
// versions of its dependencies and pnpm's overrides; packageManager is
// the one value outside them.
var npmSections = []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"}

// dependenciesOnly reports a package.json (before, after) whose only
// change is in the versions of npmSections, pnpm.overrides and
// packageManager: a script, the license or any other value that changes
// only in a version-shaped part (a host 127.0.0.1, MIT-1.0) is no update.
func dependenciesOnly(manifest [2]string) bool {
	var before, after map[string]any
	if json.Unmarshal([]byte(manifest[0]), &before) != nil || json.Unmarshal([]byte(manifest[1]), &after) != nil {
		return false
	}
	return reflect.DeepEqual(maskVersions(before), maskVersions(after))
}

// maskVersions replaces the version tokens of the values Dependabot
// updates in a package.json, leaving every other value as it is.
func maskVersions(m map[string]any) map[string]any {
	mask := func(v any) any {
		if s, ok := v.(string); ok {
			return versionToken.ReplaceAllString(s, "\x00")
		}
		return v
	}
	maskAll := func(section any) {
		if entries, ok := section.(map[string]any); ok {
			for name, v := range entries {
				entries[name] = mask(v)
			}
		}
	}
	if v, ok := m["packageManager"]; ok {
		m["packageManager"] = mask(v)
	}
	for _, s := range npmSections {
		maskAll(m[s])
	}
	if pnpm, ok := m["pnpm"].(map[string]any); ok {
		maskAll(pnpm["overrides"])
	}
	return m
}

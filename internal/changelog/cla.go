// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"errors"
	"fmt"
	"path"
	"regexp"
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
// dependencies. The author can be set by anyone, so the exemption is no
// wider than what Dependabot writes: a non-breaking build(deps),
// build(deps-dev) or ci subject, and only the files its ecosystems in
// .github/dependabot.yml change. A version bump adds no work of the
// author's that the agreement would have to cover; anything else, a
// change made by hand on Dependabot's branch included, is signed off.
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
	// github-actions: the workflows of /.
	workflow, err := path.Match(".github/workflows/*.yml", name)
	return err == nil && workflow
}

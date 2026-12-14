// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"errors"
	"fmt"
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

// dependencyUpdate reports a commit of Dependabot's whose subject is one
// .github/dependabot.yml configures. The author can be set by anyone, so
// the exemption is only as wide as a dependency update: build(deps),
// build(deps-dev) or ci, never breaking. A version bump adds no work of
// the author's that the agreement would have to cover; the review of its
// diff before the merge does what the sign-off cannot.
func dependencyUpdate(c Commit) bool {
	if c.Author != Dependabot {
		return false
	}
	msg, err := ParseText(c.Text)
	if err != nil || msg.Breaking {
		return false
	}
	switch msg.Type {
	case "build":
		return msg.Scope == "deps" || msg.Scope == "deps-dev"
	case "ci":
		return msg.Scope == "" || msg.Scope == "deps"
	}
	return false
}

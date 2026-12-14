// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/changelog"
)

func TestSignersReadsNamesAndAddresses(t *testing.T) {
	signers, err := changelog.Signers("# who signed\nAda Lovelace <Ada@Example.org>\n\n")
	if err != nil || !signers["ada@example.org"] || len(signers) != 1 {
		t.Errorf("signers %v, %v", signers, err)
	}
	if _, err := changelog.Signers("ada@example.org\n"); err == nil {
		t.Error("a line without a name is accepted")
	}
}

// A commit counts when one of its sign-offs is a signer's, whatever the
// other trailers; every commit is checked.
func TestCheckSignedOffNamesTheCommitsWithoutASigner(t *testing.T) {
	signers := map[string]bool{"ada@example.org": true}
	commits := []changelog.Commit{
		{Hash: "a1", Text: "feat: signed\n\nCo-Authored-By: Bot <bot@example.org>\nSigned-off-by: Ada <ADA@example.org>\n"},
		{Hash: "b2", Text: "fix: not signed off\n"},
		{Hash: "c3", Text: "fix: someone else\n\nSigned-off-by: Eve <eve@example.org>\n"},
	}
	err := changelog.CheckSignedOff(commits, signers)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{`"fix: not signed off"`, `"fix: someone else"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not name %s", err, want)
		}
	}
	for _, unwanted := range []string{`"feat: signed"`} {
		if strings.Contains(err.Error(), unwanted) {
			t.Errorf("%v names %s", err, unwanted)
		}
	}
}

// Dependabot's dependency updates need no sign-off; anything else under
// its name, and a person's unsigned commit, still does.
func TestCheckSignedOffExemptsOnlyDependabotsDependencyUpdates(t *testing.T) {
	signers := map[string]bool{"ada@example.org": true}
	cases := []struct {
		name   string
		commit changelog.Commit
		passes bool
	}{
		{"build(deps)", changelog.Commit{Author: changelog.Dependabot, Text: "build(deps): bump golang.org/x/net from 0.40.0 to 0.41.0\n"}, true},
		{"build(deps-dev)", changelog.Commit{Author: changelog.Dependabot, Text: "build(deps-dev): bump vitest from 4.0.0 to 4.1.0\n"}, true},
		{"ci", changelog.Commit{Author: changelog.Dependabot, Text: "ci: bump actions/checkout from 5 to 6\n"}, true},
		{"Dependabot with another type", changelog.Commit{Author: changelog.Dependabot, Text: "feat(chat): a new feature\n"}, false},
		{"Dependabot with another scope", changelog.Commit{Author: changelog.Dependabot, Text: "build(deploy): a changed build\n"}, false},
		{"Dependabot breaking", changelog.Commit{Author: changelog.Dependabot, Text: "build(deps)!: bump x\n\nBREAKING CHANGE: y\n"}, false},
		{"Dependabot not conventional", changelog.Commit{Author: changelog.Dependabot, Text: "Bump x from 1 to 2\n"}, false},
		{"a person's unsigned deps commit", changelog.Commit{Author: "Eve <eve@example.org>", Text: "build(deps): bump x from 1 to 2\n"}, false},
		{"Dependabot's name with another address", changelog.Commit{Author: "dependabot[bot] <eve@example.org>", Text: "build(deps): bump x from 1 to 2\n"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := changelog.CheckSignedOff([]changelog.Commit{tc.commit}, signers)
			if (err == nil) != tc.passes {
				t.Errorf("passes %v, want %v: %v", err == nil, tc.passes, err)
			}
		})
	}
}

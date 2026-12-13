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

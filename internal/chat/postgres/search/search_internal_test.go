// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import "testing"

// Every word is quoted, so none is syntax; from two letters on it matches
// as a prefix, and the workspace search drops the short words.
func TestTheWordsBecomeAQueryOfQuotedTerms(t *testing.T) {
	if got, want := tsquery([]string{"a", "release", `it's\`}), `'a' & 'release':* & 'it''s\\':*`; got != want {
		t.Errorf("tsquery %q, want %q", got, want)
	}
	if got := anyWord([]string{"we", "plan"}); got != `'plan':*` {
		t.Errorf("anyWord %q", got)
	}
	if got := anyWord([]string{"we"}); got != "" {
		t.Errorf("anyWord of short words %q", got)
	}
}

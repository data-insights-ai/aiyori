// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import "testing"

// The workspace search drops the short words.
func TestTheWorkspaceSearchDropsShortWords(t *testing.T) {
	if got := anyWord([]string{"we", "plan"}); got != `'plan':*` {
		t.Errorf("anyWord %q", got)
	}
	if got := anyWord([]string{"we"}); got != "" {
		t.Errorf("anyWord of short words %q", got)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"slices"
	"testing"
)

func TestMatchesCountEachWordByItsStartAndAPhraseInItsOrder(t *testing.T) {
	text := "The Release plan: releases need a plán"
	got := Matches(text, []string{"release", "release plan", "plan release", "e", "missing"})
	if want := []int{2, 1, 1, 0, 0}; !slices.Equal(got, want) {
		t.Errorf("matches %v, want %v", got, want)
	}
}

// Every word is quoted, so none is syntax; from two letters on it matches
// as a prefix.
func TestTheWordsBecomeAQueryOfQuotedTerms(t *testing.T) {
	words := []string{"a", "release", `it's\`}
	if got, want := TSQuery(words, false), `'a' & 'release':* & 'it''s\\':*`; got != want {
		t.Errorf("query %q, want %q", got, want)
	}
	if got, want := TSQuery(words[:2], true), `'a' | 'release':*`; got != want {
		t.Errorf("query of any %q, want %q", got, want)
	}
}

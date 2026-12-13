// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"slices"
	"testing"
)

func TestAKeywordNeedsALetterOrDigit(t *testing.T) {
	if _, err := normalizeKeywords([]string{"++"}); err == nil {
		t.Error("a keyword without a letter or digit was accepted")
	}
	got, err := normalizeKeywords([]string{"  Release   Notes ", "release notes"})
	if err != nil || !slices.Equal(got, []string{"release notes"}) {
		t.Errorf("normalized = %v, %v", got, err)
	}
}

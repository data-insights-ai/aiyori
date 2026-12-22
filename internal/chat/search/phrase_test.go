// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

func TestAPhraseIsFoundAsWholeWords(t *testing.T) {
	for _, c := range []struct {
		text, phrase string
		want         bool
	}{
		{"I need help", "help", true},
		{"HELP!", "help", true},
		{"unhelpful", "help", false},
		{"unhelpful help", "help", true},
		{"please do the follow-up now", "follow-up", true},
		{"a Status Update, please", "status update", true},
		{"status updates", "status update", false},
		{"über Größe", "Größe", true},
		{"we use C++ here", "c++", true},
		{"anything", " ", false},
	} {
		if got := search.HasPhrase(c.text, c.phrase); got != c.want {
			t.Errorf("%q in %q: %v", c.phrase, c.text, got)
		}
	}
}

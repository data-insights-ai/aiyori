// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A message trigger's words may be phrases or hold punctuation, as an
// event rule's did.
func TestAMessageTriggersWordsMayBePhrases(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"message","words":["follow-up","status update"]},"steps":[{"id":"p","kind":"post","text":"hi"}]}`)
	for _, text := range []string{"please do the follow-up now", "a Status Update please", "status and update apart"} {
		m := w.chat.message(w.channel, w.member, text, identity.KindPerson)
		if err := w.runs.MessagePosted(t.Context(), w.channel, m); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	if n := len(w.chat.posted()); n != 2 {
		t.Errorf("%d runs posted; want one for each phrase", n)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// Each revocation waits for a mention under way that already read the
// rules it changes, and then closes the call the mention opened: it takes
// the rules' lock exclusively. Without it the revocation committed first,
// found no call to close, and the mention's call stayed open.
func TestARevocationWaitsForAMentionUnderWayAndClosesItsCall(t *testing.T) {
	for name, c := range map[string]struct {
		direct, persons bool
		revoke          func(w mentionWorld) error
	}{
		// Ada asks Bob's agent in their direct conversation while Bob keeps
		// it to himself from now on.
		"its owner narrows members to the owner": {direct: true, persons: true, revoke: func(w mentionWorld) error {
			_, err := w.s.OptIn(w.byBob, w.agent, invocations.EnvelopeVersion, invocations.AskersOwner)
			return err
		}},
		"the conversation off": {revoke: func(w mentionWorld) error {
			_, err := w.s.SwitchConversation(w.ada, w.channel, true)
			return err
		}},
		"a yes withdrawn": {direct: true, revoke: func(w mentionWorld) error {
			return w.s.WithdrawConsent(w.ada, w.direct, w.agent)
		}},
		"the owner opts out": {revoke: func(w mentionWorld) error {
			return w.s.OptOut(w.admin, w.agent)
		}},
		"the workspace off": {revoke: func(w mentionWorld) error {
			_, err := w.s.SetMentionWithoutMembership(w.admin, false)
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := mentioningOf(t, c.persons)
			conversation := w.channel
			if c.direct {
				conversation = w.direct
			}
			posted := make(chan error, 1)
			go func() {
				_, err := w.messages.Post(w.ada, conversation, chat.NewMessage{Markdown: chattest.Mention(w.agent) + " please look"})
				posted <- err
			}()
			<-w.port.invoked
			revoked := make(chan error, 1)
			go func() { revoked <- c.revoke(w) }()
			testdb.AwaitLockWait(t, w.pool, 1)
			w.resume()
			if err := <-posted; err != nil {
				t.Fatalf("the post: %v", err)
			}
			if err := <-revoked; err != nil {
				t.Fatalf("the revocation: %v", err)
			}
			open, err := w.store.OpenWithoutMembership(t.Context(), w.agent, conversation)
			if err != nil || len(open) != 0 {
				t.Errorf("open after the revocation %+v, %v", open, err)
			}
		})
	}
}

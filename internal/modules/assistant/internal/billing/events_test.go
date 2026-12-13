// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type admins []uuid.UUID

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a, nil }

// Every change of a key tells whoever manages it, by ids only: the
// admins and the channel for a channel's key, only its person for a
// person's.
func TestEveryChangeOfAKeyTellsWhoeverManagesIt(t *testing.T) {
	w := newWorld(t, nil)
	org := w.create(w.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "anthropic"})
	ch := w.create(w.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: w.general, Provider: "anthropic"})
	adas := w.create(w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic"})
	if _, err := w.service.SetLimits(w.admin, ch.ID, new(billing.Micros(5)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.ReplaceSecret(w.ada, adas.ID, "sk-test-87654321"); err != nil {
		t.Fatal(err)
	}
	if err := w.service.DeleteKey(w.admin, org.ID); err != nil {
		t.Fatal(err)
	}
	admin, channel, ada := chat.UserTopic(w.adminID), chat.ChannelTopic(w.general), chat.UserTopic(w.adaID)
	want := []struct {
		key    billing.KeyView
		topics []string
	}{{org, []string{admin}}, {ch, []string{channel, admin}}, {adas, []string{ada}}, {ch, []string{channel, admin}}, {adas, []string{ada}}, {org, []string{admin}}}
	events := w.store.Events()
	if len(events) != len(want) {
		t.Fatalf("%d events: %+v", len(events), events)
	}
	for i, x := range want {
		ev := events[i]
		if ev.Type != assistant.AIKeyUpdated || ev.ID != x.key.ID || ev.Scope != string(x.key.Scope) || ev.OwnerID != x.key.OwnerID ||
			!slices.Equal(ev.Topics, x.topics) {
			t.Errorf("event %d: %+v, want topics %v", i, ev, x.topics)
		}
	}
	payload, err := events[2].Payload()
	if err != nil || string(payload) != `{"keyId":"`+adas.ID.String()+`","ownerId":"`+w.adaID.String()+`","scope":"person","type":"ai_key.updated"}` {
		t.Errorf("payload %s, %v", payload, err)
	}
}

// The policy, a person's limit and the search model tell the admins, who
// manage them, and nobody else.
func TestBillingSettingsTellTheAdmins(t *testing.T) {
	w := newWorld(t, nil)
	if _, err := w.service.SetPolicy(w.admin, billing.PolicyMixed); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.SetPersonLimit(w.admin, w.adaID, 2_000_000); err != nil {
		t.Fatal(err)
	}
	if err := w.service.DeletePersonLimit(w.admin, w.adaID); err != nil {
		t.Fatal(err)
	}
	events := w.store.Events()
	if len(events) != 3 {
		t.Fatalf("%d events: %+v", len(events), events)
	}
	for _, ev := range events {
		if ev.Type != assistant.BillingChanged || !slices.Equal(ev.Topics, []string{chat.UserTopic(w.adminID)}) {
			t.Errorf("event %+v", ev)
		}
	}
	if payload, err := events[0].Payload(); err != nil || string(payload) != `{"type":"billing.changed"}` {
		t.Errorf("payload %s, %v", payload, err)
	}
}

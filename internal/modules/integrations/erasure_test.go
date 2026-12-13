// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// The webhooks of a deleted account go, without a caller, and their
// accounts leave the channel; other people's stay.
func TestADeletedAccountsWebhooksGo(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	mine := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Mine"})
	theirs := h.Webhook(bob, h.Channel(bob, "builds", chat.KindPublic).ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Theirs"})

	if err := h.Service.RemoveWebhooksOf(t.Context(), aliceID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.IntegrationByID(t.Context(), mine.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the deleted account's webhook stays: %v", err)
	}
	if _, err := h.Store.IntegrationByID(t.Context(), theirs.ID); err != nil {
		t.Errorf("someone else's webhook went: %v", err)
	}
	members, _ := h.Chats.Members(alice, c.ID)
	if slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == mine.AccountID }) {
		t.Error("the deleted webhook's account is still a member")
	}
}

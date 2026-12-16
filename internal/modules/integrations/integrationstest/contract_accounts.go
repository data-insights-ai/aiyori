// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// accounts holds a service account's webhook: one per account, no
// channel, listed apart from the channels' webhooks, and its account no
// integration's.
func accounts(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	ada, grok := uuid.NewV7(), uuid.NewV7()
	hook := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindAccount, Name: "Grok", AccountID: grok, URL: "https://tool.example.org/",
		SecretSalt: bytes.Repeat([]byte{3}, 16), CreatedBy: ada, CreatedAt: now,
	}
	channel := webhook(integrations.KindOutgoing, uuid.NewV7(), ada)
	insert(t, s, hook, channel)
	again := hook
	again.ID = uuid.NewV7()
	err := s.InsertIntegration(ctx, again)
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a second webhook of the account: %v", err)
	}
	got, err := s.AccountWebhookOf(ctx, grok)
	if err != nil || got.ID != hook.ID || got.ChannelID != (uuid.UUID{}) || got.URL != hook.URL {
		t.Errorf("the account's: %+v, %v", got, err)
	}
	_, err = s.AccountWebhookOf(ctx, uuid.NewV7())
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("an account without: %v", err)
	}
	list, err := s.AccountWebhooks(ctx)
	if err != nil || !slices.Equal(ids(list), []uuid.UUID{hook.ID}) {
		t.Errorf("the accounts' webhooks: %+v, %v", list, err)
	}
	yes, err := s.IsIntegrationAccount(ctx, grok)
	if err != nil || yes {
		t.Errorf("the account is an integration's: %v, %v", yes, err)
	}
	working, err := s.WorkingWebhooks(ctx)
	if err != nil || !slices.Equal(ids(working), []uuid.UUID{channel.ID}) {
		t.Errorf("working webhooks: %+v, %v", working, err)
	}
}

// accountsAmong reads the webhooks and the integrations' accounts of a
// list of accounts at once, leaving out the others.
func accountsAmong(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	ada, grok := uuid.NewV7(), uuid.NewV7()
	hook := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindAccount, Name: "Grok", AccountID: grok, URL: "https://tool.example.org/",
		SecretSalt: bytes.Repeat([]byte{3}, 16), CreatedBy: ada, CreatedAt: now,
	}
	channel := webhook(integrations.KindOutgoing, uuid.NewV7(), ada)
	insert(t, s, hook, channel)
	of, err := s.AccountWebhooksOf(ctx, []uuid.UUID{grok, ada, channel.AccountID})
	if err != nil || !slices.Equal(ids(of), []uuid.UUID{hook.ID}) {
		t.Errorf("the webhooks of grok, ada and the outgoing webhook's account: %+v, %v", of, err)
	}
	among, err := s.IntegrationAccountsAmong(ctx, []uuid.UUID{grok, ada, channel.AccountID})
	if err != nil || !slices.Equal(among, []uuid.UUID{channel.AccountID}) {
		t.Errorf("the integrations' accounts among grok, ada and the outgoing webhook's: %v, %v", among, err)
	}
}

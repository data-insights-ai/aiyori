// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// What a webhook sends for an account is what its keys may read: a live
// key with chat:read for the conversation, none limited to other ones.
// The keys go straight into the store: issuing them has its own tests,
// and this contract's scopes are identity's alone.
func TestAServiceAccountsKeysDecideWhatItReads(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Member().Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	ops, dm := uuid.NewV7(), uuid.NewV7()
	key := func(scope string, channels []uuid.UUID, expires time.Time) {
		t.Helper()
		k := identity.APIKey{
			ID: uuid.NewV7(), UserID: bot.ID, Name: scope, SecretHash: make([]byte, 32), Scopes: []string{scope},
			Channels: channels, CreatedAt: h.Now, ExpiresAt: expires,
		}
		err := h.Store.InsertAPIKey(t.Context(), k)
		if err != nil {
			t.Fatal(err)
		}
	}
	reads := func(channel uuid.UUID) bool {
		t.Helper()
		ok, err := h.accounts.KeyReads(t.Context(), bot.ID, channel)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if reads(ops) {
		t.Error("reads without a key")
	}
	key(identity.ScopeChatWrite, nil, h.Now.Add(time.Hour))
	key(identity.ScopeChatRead, nil, h.Now.Add(-time.Hour))
	if reads(ops) {
		t.Error("reads with a key without chat:read or an expired one")
	}
	key(identity.ScopeChatRead, []uuid.UUID{ops}, h.Now.Add(time.Hour))
	if !reads(ops) || reads(dm) {
		t.Errorf("a key limited to ops reads ops %v, the direct conversation %v", reads(ops), reads(dm))
	}

	got, err := h.accounts.ServiceAccount(t.Context(), bot.ID)
	if err != nil || got.OwnerID == nil || got.Kind != identity.KindService {
		t.Errorf("the account %+v, %v", got, err)
	}
	_, err = h.accounts.ServiceAccount(t.Context(), *bot.OwnerID)
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a person as a service account: %v", err)
	}
}

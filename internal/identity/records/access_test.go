// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
)

// The export's account data names the sessions, keys without a token or
// hash.
func TestAccountDataHoldsAccessWithoutSecrets(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	if _, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(bob.Token), identity.NewAPIKey{
		Name: "CI", Scopes: []string{identity.ScopeIdentityRead},
	}); err != nil {
		t.Fatal(err)
	}
	d, err := h.records.AccountData(context.Background(), bob.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := d.Access
	if len(a.Sessions) != 1 || a.Sessions[0].TokenHash != nil {
		t.Errorf("sessions %+v", a.Sessions)
	}
	if len(a.APIKeys) != 1 || a.APIKeys[0].Name != "CI" || a.APIKeys[0].SecretHash != nil {
		t.Errorf("keys %+v", a.APIKeys)
	}
}

// The export names the person's own service accounts, disabled ones too,
// and the keys they issued them, without a secret.
func TestAccountDataHoldsTheOwnServiceAccountsAndTheirKeys(t *testing.T) {
	h := newHarness(t)
	bob := h.Member()
	accounts := externalagents.New(h.Service, h.Store)
	grok, err := accounts.CreateServiceAccount(h.As(bob.Token), externalagents.NewServiceAccount{DisplayName: "Grok"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = accounts.CreateServiceAccountKey(h.As(bob.Token), grok.ID, identity.NewAPIKey{Name: "tool", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := h.records.AccountData(context.Background(), bob.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	owned := d.Access.ServiceAccounts
	if len(owned) != 1 || owned[0].Account.ID != grok.ID || len(owned[0].APIKeys) != 1 ||
		owned[0].APIKeys[0].Name != "tool" || owned[0].APIKeys[0].SecretHash != nil {
		t.Errorf("service accounts %+v", owned)
	}
}

// Ended access goes 90 days after its end; what is live, or
// ended since, stays.
func TestEndedAccessIsDeletedAfterNinetyDays(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	bob := h.Member()
	h.Advance(h.Service.Kernel().Settings().IdleTimeout + records.KeptEnded - time.Minute)
	carol := h.Admin()
	if _, err := h.records.SweepEnded(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.SessionByID(ctx, bob.SessionID); err != nil {
		t.Errorf("Bob's session before the time is over: %v, want it kept", err)
	}
	h.Advance(time.Minute)
	n, err := h.records.SweepEnded(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.SessionByID(ctx, bob.SessionID); !errors.Is(err, identity.ErrNotFound) || n == 0 {
		t.Errorf("Bob's session after 7 idle and 90 more days: %v, deleted %d; want it deleted", err, n)
	}
	if _, err := h.Service.Authenticate(ctx, carol.Token); err != nil {
		t.Errorf("a live session: %v", err)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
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
	accounts := serviceaccounts.New(h.Service, h.Store)
	grok, err := accounts.CreateServiceAccount(h.As(bob.Token), serviceaccounts.NewServiceAccount{DisplayName: "Grok"})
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

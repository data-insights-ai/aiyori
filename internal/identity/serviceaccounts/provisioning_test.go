// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// A provisioning connection's service account takes no key here: its one
// key comes from the connection and its rotation, so none outlives a
// rotation. Its keys are neither listed nor revoked here either.
func TestAProvisioningAccountTakesNoKeyOfItsOwn(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	provider := signon.SignOnProvider{ID: uuid.NewV7(), Kind: signon.KindOIDC, Name: "Okta", Issuer: "https://example.okta.com", ClientID: "aiyori",
		CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := h.Store.InsertSignOnProvider(t.Context(), provider); err != nil {
		t.Fatal(err)
	}
	c, err := provisioning.New(h.Service, h.Store).Connect(admin, provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.accounts.CreateServiceAccountKey(admin, c.AccountID, identity.NewAPIKey{Name: "extra", Scopes: []string{identity.ScopeScimWrite}})
	if !errors.Is(err, serviceaccounts.ErrProvisioningAccount) || !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an extra key: %v", err)
	}
	if _, err := h.accounts.ServiceAccountKeys(admin, c.AccountID); !errors.Is(err, serviceaccounts.ErrProvisioningAccount) {
		t.Errorf("its keys listed: %v", err)
	}
	other, err := h.accounts.CreateServiceAccount(admin, serviceaccounts.NewServiceAccount{DisplayName: "Deploy bot", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	// Who reads a service account learns it is a connection's, which the
	// invocations module derives its runtime none from (ADR 0040).
	got, err := h.accounts.ServiceAccount(t.Context(), c.AccountID)
	if err != nil || got.Provisions == nil || got.Provisions.ID != provider.ID {
		t.Errorf("the connection's account %+v, %v", got.Provisions, err)
	}
	got, err = h.accounts.ServiceAccount(t.Context(), other.ID)
	if err != nil || got.Provisions != nil {
		t.Errorf("another account provisions %+v, %v", got.Provisions, err)
	}
	if _, err := h.accounts.CreateServiceAccountKey(admin, other.ID, identity.NewAPIKey{Name: "ci", Scopes: []string{identity.ScopeIdentityRead}}); err != nil {
		t.Errorf("another service account's key: %v", err)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package externalagents_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// A workflow's account takes no key and no webhook, an admin's neither,
// and a key that reached it anyway (written before, or past this check)
// authenticates nothing, as a key or through PrincipalOf; the module acts
// as it without a key, which still works.
func TestAWorkflowsAccountHoldsNoKey(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	account, err := h.accounts.CreateWorkflowAccount(admin, "Workflow: Standup")
	if err != nil {
		t.Fatal(err)
	}
	req := identity.NewAPIKey{Name: "tool", Scopes: []string{identity.ScopeIdentityRead}}
	_, err = h.accounts.CreateServiceAccountKey(admin, account.ID, req)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("an admin's key for a workflow's account: %v; want forbidden", err)
	}
	issued, err := keys.Issue(t.Context(), h.Service.Kernel(), identity.Principal{UserID: account.ID, Role: account.Role}, account, req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Service.AuthenticateKey(t.Context(), issued.Token)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a key of a workflow's account authenticated: %v", err)
	}
	_, err = h.Service.PrincipalOf(t.Context(), account.ID, issued.Key.ID)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a key of a workflow's account rebuilt: %v", err)
	}
	p, err := h.Service.PrincipalOf(t.Context(), account.ID, uuid.UUID{})
	if err != nil || p.UserID != account.ID || p.KeyID != (uuid.UUID{}) {
		t.Errorf("the account without a key: %+v %v", p, err)
	}
	// No outgoing webhook is set on it, an admin's neither, nor read or
	// deleted: the integrations module finds no such service account, so
	// none delivers what reaches it to a tool.
	err = h.accounts.MayChangeWebhook(admin, account.ID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a webhook for a workflow's account: %v; want forbidden", err)
	}
	_, err = h.accounts.ServiceAccount(admin, account.ID)
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a workflow's account found for its webhook: %v", err)
	}
	// An integration's account keeps what it had: an admin issues it a key.
	hook, err := h.accounts.CreateIntegrationAccount(admin, "Deploy hook")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.accounts.CreateServiceAccountKey(admin, hook.ID, req); err != nil {
		t.Errorf("an integration account's key: %v", err)
	}
}

// An integration's account that becomes its copied workflow's takes no
// key from then on, and the keys an admin issued it are revoked, as the
// release before reads them, so a rollback lets none in again; each key
// revoked is audited, by no one. Adopting it twice changes nothing more.
func TestAnAdoptedIntegrationAccountKeepsNoKey(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	admin := h.As(h.Admin().Token)
	hook, err := h.accounts.CreateIntegrationAccount(admin, "Deploy hook")
	if err != nil {
		t.Fatal(err)
	}
	req := identity.NewAPIKey{Name: "tool", Scopes: []string{identity.ScopeIdentityRead}}
	issued, err := h.accounts.CreateServiceAccountKey(admin, hook.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := h.accounts.AdoptForWorkflow(t.Context(), hook.ID); err != nil {
			t.Fatal(err)
		}
	}
	_, err = h.Service.AuthenticateKey(t.Context(), issued.Token)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("an adopted account's key authenticated: %v", err)
	}
	key, err := h.Store.APIKeyByID(t.Context(), issued.Key.ID)
	if err != nil || !key.Revoked {
		t.Errorf("the key as the release before reads it: %+v %v", key, err)
	}
	var revoked []audit.Entry
	for _, e := range log.Entries() {
		if e.Action == audit.APIKeyRevoked {
			revoked = append(revoked, e)
		}
	}
	if len(revoked) != 1 || revoked[0].Target != identity.KeyTarget(issued.Key.ID) || revoked[0].Actor != (uuid.UUID{}) ||
		revoked[0].Details["owner"] != hook.ID.String() {
		t.Errorf("audited %+v; want the one key revoked by no one", revoked)
	}
	_, err = h.accounts.CreateServiceAccountKey(admin, hook.ID, req)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a new key for an adopted account: %v; want forbidden", err)
	}
	if err := h.accounts.AdoptForWorkflow(t.Context(), h.Admin().User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a person adopted: %v; want forbidden", err)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An operation of the other runtime tells only whoever manages the agent
// that it runs elsewhere (wrongRuntime); everyone else hears the module's
// not found, as for an id that is no agent, so an id tells them nothing
// (ADR 0040).
func TestOnlyAnAgentsManagerHearsItRunsElsewhere(t *testing.T) {
	h := newHarness(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	hosted := identity.User{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper", OwnerID: &ada, Role: identity.RoleMember}
	org := identity.User{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Research", Role: identity.RoleMember}
	for _, u := range []identity.User{hosted, org} {
		if err := h.store.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	session := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
	}
	key := func(scopes ...string) context.Context {
		p := identity.Principal{UserID: bob, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: scopes}
		return identity.WithPrincipal(t.Context(), p.ForOperation(identity.ScopeIdentityRead))
	}
	notFound := errors.New("not found")
	for name, c := range map[string]struct {
		ctx   context.Context
		agent uuid.UUID
		want  error
	}{
		"its owner":                          {session(ada, identity.RoleMember), hosted.ID, identity.ErrWrongRuntime},
		"an admin":                           {session(bob, identity.RoleAdmin), org.ID, identity.ErrWrongRuntime},
		"another member, a person's agent":   {session(bob, identity.RoleMember), hosted.ID, notFound},
		"another member, the organization's": {session(bob, identity.RoleMember), org.ID, notFound},
		"an admin's key without admin scope": {key(identity.ScopeIdentityRead), org.ID, notFound},
		"an admin's key with it":             {key(identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead), org.ID, identity.ErrWrongRuntime},
		"an id that is no account":           {session(bob, identity.RoleAdmin), uuid.NewV7(), notFound},
	} {
		err := identity.OrWrongRuntime(c.ctx, h.service, c.agent, identity.RuntimeExternal, notFound, notFound)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	err := identity.OrWrongRuntime(session(ada, identity.RoleMember), h.service, hosted.ID, identity.RuntimeHosted, notFound, notFound)
	if !errors.Is(err, notFound) {
		t.Errorf("its own runtime: %v", err)
	}
}

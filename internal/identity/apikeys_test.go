// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

func (h *harness) member() identity.SignedIn {
	h.t.Helper()
	invite, err := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		h.t.Fatal(err)
	}
	signedIn, _ := h.register(invite.Link, "Bob")
	return signedIn
}

func (h *harness) asKey(token string) (context.Context, error) { return h.asKeyIn(token, "") }

// asKeyIn is the key's caller in an operation of scope, as the API's
// scopes middleware puts it.
func (h *harness) asKeyIn(token, scope string) (context.Context, error) {
	p, err := h.service.AuthenticateKey(context.Background(), token)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(context.Background(), p.ForOperation(scope)), nil
}

func TestAKeyActsForItsOwnerWithinItsScopes(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	issued, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(issued.Token, "aiyori_") || issued.Key.ExpiresAt != h.now.Add(90*24*time.Hour) {
		t.Errorf("token %q…, expires %v", issued.Token[:7], issued.Key.ExpiresAt)
	}
	ctx, err := h.asKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if p.UserID != bob.User.ID || !p.Allows(identity.ScopeIdentityRead) || p.Allows(identity.ScopeIdentityWrite) {
		t.Errorf("principal %+v", p)
	}
	if me, err := h.service.Me(ctx); err != nil || me.ID != bob.User.ID {
		t.Errorf("Me with the key: %v, %v", me.ID, err)
	}
}

func TestAKeyStopsWorkingWhenRevokedExpiredOrItsOwnerIsDisabled(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	in := time.Hour
	until := h.now.Add(in)
	revoked, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "a", Scopes: []string{identity.ScopeIdentityRead}})
	short, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "b", Scopes: []string{identity.ScopeIdentityRead}, ExpiresAt: &until})
	owned, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "c", Scopes: []string{identity.ScopeIdentityRead}})

	if err := h.keys.RevokeMyAPIKey(h.as(bob.Token), revoked.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.asKey(revoked.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("revoked: %v", err)
	}
	h.advance(in)
	if _, err := h.asKey(short.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("expired: %v", err)
	}
	_ = h.store.SetUserDisabled(context.Background(), bob.User.ID, &h.now)
	if _, err := h.asKey(owned.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("owner disabled: %v", err)
	}
}

// A key issued before the prefix became "aiyori" is the same record under
// "omk": the prefix is neither stored nor hashed, so swapping it is exactly
// such a key.
func TestAKeyIssuedAsOmkStillAuthenticates(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	issued, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "old", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	old := "omk_" + strings.TrimPrefix(issued.Token, "aiyori_")
	ctx, err := h.asKey(old)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if p.UserID != bob.User.ID || p.KeyID != issued.Key.ID || !p.Allows(identity.ScopeIdentityRead) {
		t.Errorf("principal %+v", p)
	}
}

func TestForgedTokensAreRefusedAlike(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	issued, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "a", Scopes: []string{identity.ScopeIdentityRead}})
	parts := strings.Split(issued.Token, "_")
	id, secret := parts[1], parts[2]
	forged := []string{"", "aiyori_x", "aiyori_" + id + "_wrong", "omk_" + id + "_wrong", "aiyori_0193a5d0-0000-7000-8000-000000000000_secret"}
	// The right id and secret under any other prefix are refused too.
	for _, prefix := range []string{"rho", "OMK", "Aiyori", "aiyorix", "om", ""} {
		forged = append(forged, prefix+"_"+id+"_"+secret)
	}
	for _, token := range forged {
		if _, err := h.asKey(token); !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("%q: %v, want ErrUnauthenticated", token, err)
		}
	}
}

func TestAdminsRunServiceAccountsThroughKeys(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	bob := h.member()
	bot, err := h.serviceAccounts.CreateServiceAccount(h.as(admin.Token), serviceaccounts.NewServiceAccount{DisplayName: "Deploy bot", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	if bot.Kind != identity.KindService || bot.Email != "" {
		t.Errorf("service account %+v", bot)
	}
	_, err = h.serviceAccounts.CreateServiceAccount(h.as(bob.Token), serviceaccounts.NewServiceAccount{DisplayName: "Ours", Personal: new(false)})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member creates the workspace's service account: %v", err)
	}
	for _, role := range []identity.Role{identity.RoleGuest, identity.RoleCompliance} {
		_, err := h.serviceAccounts.CreateServiceAccount(h.as(admin.Token), serviceaccounts.NewServiceAccount{DisplayName: "Robot " + string(role), Role: role})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("a service account of role %s: %v", role, err)
		}
	}
	_, err = h.serviceAccounts.CreateServiceAccountKey(h.as(admin.Token), bob.User.ID, identity.NewAPIKey{Name: "x", Scopes: []string{identity.ScopeIdentityRead}})
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("an admin issues a key for a person: %v, want ErrNotFound", err)
	}
	_, err = h.serviceAccounts.CreateServiceAccountKey(h.as(admin.Token), bot.ID, identity.NewAPIKey{Name: "x", Scopes: []string{identity.ScopeIdentityAdminRead}})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an admin scope for a member service account: %v, want ErrInvalidInput", err)
	}

	issued, err := h.serviceAccounts.CreateServiceAccountKey(h.as(admin.Token), bot.ID, identity.NewAPIKey{
		Name: "prod", Scopes: []string{identity.ScopeIdentityRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := h.asKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	if me, _ := h.service.Me(ctx); me.ID != bot.ID {
		t.Errorf("the key acts as %v, want the bot", me.ID)
	}
	keys, _ := h.serviceAccounts.ServiceAccountKeys(h.as(admin.Token), bot.ID)
	if len(keys) != 1 || keys[0].Name != "prod" {
		t.Errorf("keys %+v", keys)
	}
	if err := h.serviceAccounts.RevokeServiceAccountKey(h.as(admin.Token), bot.ID, issued.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.asKey(issued.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after revocation: %v", err)
	}
}

// Work that runs later (the scheduled messages' round) gets the principal its author
// would authenticate with now, so a scheduled post ends with the key.
func TestPrincipalOfRebuildsTheCallerAsTheyAreNow(t *testing.T) {
	channel := uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	bob := h.member()
	reads[channel] = []uuid.UUID{bob.User.ID}
	until := h.now.Add(time.Hour)
	short, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "b", Scopes: []string{identity.ScopeIdentityRead}, ExpiresAt: &until})
	revoked, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "r", Scopes: []string{identity.ScopeIdentityRead}})
	ctx := context.Background()
	p, err := h.service.PrincipalOf(ctx, bob.User.ID, short.Key.ID)
	if err != nil || p.KeyID != short.Key.ID || !p.Allows(identity.ScopeIdentityRead) || p.Allows(identity.ScopeChatWrite) {
		t.Errorf("key: %+v, %v", p, err)
	}
	if p, err := h.service.PrincipalOf(ctx, bob.User.ID, uuid.UUID{}); err != nil || p.ViaKey() || p.Role != identity.RoleMember {
		t.Errorf("session: %+v, %v", p, err)
	}
	// A key limited to channels stays limited for work done on its behalf.
	limited, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{
		Name: "l", Scopes: []string{identity.ScopeIdentityRead}, Channels: []uuid.UUID{channel},
	})
	if p, err := h.service.PrincipalOf(ctx, bob.User.ID, limited.Key.ID); err != nil || !p.Limited() || !p.Reaches(channel) || p.Reaches(uuid.NewV7()) {
		t.Errorf("limited key: %+v, %v", p, err)
	}
	_ = h.keys.RevokeMyAPIKey(h.as(bob.Token), revoked.Key.ID)
	if _, err := h.service.PrincipalOf(ctx, bob.User.ID, revoked.Key.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("revoked: %v", err)
	}
	if _, err := h.service.PrincipalOf(ctx, h.admin().User.ID, short.Key.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("someone else's key: %v", err)
	}
	h.advance(time.Hour)
	if _, err := h.service.PrincipalOf(ctx, bob.User.ID, short.Key.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("expired: %v", err)
	}
	_ = h.store.SetUserDisabled(ctx, bob.User.ID, &h.now)
	if _, err := h.service.PrincipalOf(ctx, bob.User.ID, uuid.UUID{}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("disabled: %v", err)
	}
}

func TestAnyoneSignedInGetsAnIntegrationAccountForTheirIntegration(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	bot, err := h.serviceAccounts.CreateIntegrationAccount(h.as(bob.Token), "  Deploy bot ")
	if err != nil {
		t.Fatal(err)
	}
	if bot.Kind != identity.KindService || bot.Role != identity.RoleMember || bot.DisplayName != "Deploy bot" || *bot.CreatedBy != bob.User.ID {
		t.Errorf("integration account %+v", bot)
	}
	if _, err := h.serviceAccounts.CreateIntegrationAccount(t.Context(), "x"); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("without a caller: %v", err)
	}
}

func TestADeletedIntegrationsAccountIsDisabledAndNothingElseIs(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	bot, err := h.serviceAccounts.CreateIntegrationAccount(h.as(bob.Token), "Deploy bot")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.serviceAccounts.DisableIntegrationAccount(h.as(bob.Token), bob.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a person: %v", err)
	}
	if err := h.serviceAccounts.DisableIntegrationAccount(h.as(bob.Token), bot.ID); err != nil {
		t.Fatal(err)
	}
	if active, _ := h.service.ActiveOf(t.Context(), []uuid.UUID{bot.ID, bob.User.ID}); len(active) != 1 || active[0] != bob.User.ID {
		t.Errorf("active %v", active)
	}
}

// Revoking a key tells the api whose connections to reconnect, and the
// key no longer counts as active for realtime.
func TestARevokedKeyEndsItsRealtimeAccess(t *testing.T) {
	var reconnected []uuid.UUID
	h := newHarness(t, identity.WithKeyRevoked(func(_ context.Context, owner uuid.UUID) { reconnected = append(reconnected, owner) }))
	admin := h.admin()
	ctx := h.as(admin.Token)
	issued, err := h.keys.CreateMyAPIKey(ctx, identity.NewAPIKey{Name: "bot", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Admit(t.Context(), issued.Key.UserID, issued.Key.ID, uuid.UUID{}); err != nil {
		t.Fatalf("a new key: %v", err)
	}
	if err := h.keys.RevokeMyAPIKey(ctx, issued.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Admit(t.Context(), issued.Key.UserID, issued.Key.ID, uuid.UUID{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a revoked key: %v, want ErrUnauthenticated", err)
	}
	if len(reconnected) != 1 || reconnected[0] != issued.Key.UserID {
		t.Errorf("reconnected %v, want the owner", reconnected)
	}
}

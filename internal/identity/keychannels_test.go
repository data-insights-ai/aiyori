// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

func TestAKeyLimitedToChannelsCarriesThemSorted(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	bob := h.member()
	reads[a], reads[b] = []uuid.UUID{bob.User.ID}, []uuid.UUID{bob.User.ID}
	issued, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{
		Name: "bot", Scopes: []string{identity.ScopeIdentityRead}, Channels: []uuid.UUID{b, a},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(issued.Key.Channels, []uuid.UUID{a, b}) {
		t.Errorf("channels %v, want %v sorted", issued.Key.Channels, []uuid.UUID{a, b})
	}
	ctx, err := h.asKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if !p.Limited() || !p.Reaches(a) || !p.Reaches(b) || p.Reaches(uuid.NewV7()) {
		t.Errorf("principal %+v reaches the wrong channels", p)
	}
}

func TestAKeyWithoutAListReachesEverything(t *testing.T) {
	h := newHarness(t)
	bob := h.member()
	issued, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "ci", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := h.asKey(issued.Token)
	p, _ := identity.PrincipalFrom(ctx)
	if p.Limited() || !p.Reaches(uuid.NewV7()) {
		t.Errorf("an unlimited key %+v does not reach every channel", p)
	}
	session, _ := identity.PrincipalFrom(h.as(bob.Token))
	if session.Limited() || !session.Reaches(uuid.NewV7()) {
		t.Errorf("a session %+v does not reach every channel", session)
	}
}

func TestAKeyIsLimitedOnlyToChannelsItsAccountReads(t *testing.T) {
	mine, foreign := uuid.NewV7(), uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	bob := h.member()
	reads[mine] = []uuid.UUID{bob.User.ID}
	tooMany := make([]uuid.UUID, identity.MaxKeyChannels+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewV7()
		reads[tooMany[i]] = []uuid.UUID{bob.User.ID}
	}
	for name, channels := range map[string][]uuid.UUID{
		"empty": {}, "unreadable": {mine, foreign}, "twice": {mine, mine}, "too many": tooMany,
	} {
		_, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "k", Scopes: []string{identity.ScopeIdentityRead}, Channels: channels})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestAServiceAccountKeyIsCheckedAgainstTheAccountsChannels(t *testing.T) {
	channel := uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	admin := h.admin()
	ctx := h.as(admin.Token)
	account, err := h.serviceAccounts.CreateServiceAccount(ctx, serviceaccounts.NewServiceAccount{DisplayName: "Assistant", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	reads[channel] = []uuid.UUID{admin.User.ID} // the admin reads it, the account does not
	req := identity.NewAPIKey{Name: "assistant", Scopes: []string{identity.ScopeIdentityRead}, Channels: []uuid.UUID{channel}}
	if _, err := h.serviceAccounts.CreateServiceAccountKey(ctx, account.ID, req); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a channel only the admin reads: %v, want ErrInvalidInput", err)
	}
	reads[channel] = append(reads[channel], account.ID)
	if _, err := h.serviceAccounts.CreateServiceAccountKey(ctx, account.ID, req); err != nil {
		t.Errorf("a channel the account reads: %v", err)
	}
}

// An admin's key limited to channels has admin rights only in them, and
// none workspace-wide.
func TestALimitedAdminKeyIsAnAdminOnlyInItsChannels(t *testing.T) {
	allowed, other := uuid.NewV7(), uuid.NewV7()
	key := identity.Principal{
		UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatAdminWrite},
	}.ForOperation(identity.ScopeChatWrite)
	if !key.ActsAsAdmin() || !key.ActsAsAdminIn(other) {
		t.Error("an unlimited admin key must act as admin")
	}
	key.Channels = []uuid.UUID{allowed}
	if key.ActsAsAdmin() || key.ActsAsAdminIn(other) || !key.ActsAsAdminIn(allowed) {
		t.Errorf("limited key: workspace %v, other %v, allowed %v", key.ActsAsAdmin(), key.ActsAsAdminIn(other), key.ActsAsAdminIn(allowed))
	}
}

// A key acts as admin only in the area and at the level of its admin
// scopes, as the operation it is in names them (ADR 0009); outside an
// operation, or of an account that is no admin, never. A session admin
// always does.
func TestAnAdminKeyActsAsAdminOnlyInItsAreas(t *testing.T) {
	key := identity.Principal{
		UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{
			identity.ScopeChatWrite, identity.ScopeChatAdminWrite, identity.ScopeIdentityAdminRead,
		},
	}
	for scope, want := range map[string]bool{
		identity.ScopeChatWrite: true, identity.ScopeChatRead: false, identity.ScopeIdentityRead: true, identity.ScopeIdentityWrite: false,
		"workspace:write": false, "": false,
	} {
		if got := key.ForOperation(scope).ActsAsAdmin(); got != want {
			t.Errorf("in %q: %v, want %v", scope, got, want)
		}
	}
	member := key
	member.Role = identity.RoleMember
	if member.ForOperation(identity.ScopeChatWrite).ActsAsAdmin() {
		t.Error("a member's key with an admin scope acts as admin")
	}
	if !(identity.Principal{UserID: key.UserID, Role: identity.RoleAdmin}).ActsAsAdmin() {
		t.Error("a session admin does not act as admin")
	}
}

// Work done later for a key's caller is done step by step as an
// operation would be (Principal.Doing): a step the key has no scope for
// is refused, and an admin's key acts as admin in it only with that
// area's admin scope. A browser session's caller passes as before.
func TestWorkForAKeyDoesNoMoreThanTheKey(t *testing.T) {
	key := identity.Principal{
		UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatWrite, identity.ScopeScheduleWrite},
	}
	if _, err := key.Doing(identity.ScopeMemoryWrite); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a step without scope: %v", err)
	}
	if p, err := key.Doing(identity.ScopeChatWrite); err != nil || p.ActsAsAdmin() {
		t.Errorf("without chat:admin-write: admin %v, %v", p.ActsAsAdmin(), err)
	}
	key.Scopes = append(key.Scopes, identity.ScopeChatAdminWrite)
	if p, err := key.Doing(identity.ScopeChatWrite); err != nil || !p.ActsAsAdmin() {
		t.Errorf("with chat:admin-write: admin %v, %v", p.ActsAsAdmin(), err)
	}
	if p, err := (identity.Principal{UserID: key.UserID, Role: identity.RoleAdmin}).Doing(identity.ScopeMemoryWrite); err != nil || !p.ActsAsAdmin() {
		t.Errorf("a session: admin %v, %v", p.ActsAsAdmin(), err)
	}
}

// Only a compliance account manages legal holds, and not through a key
// limited to channels.
func TestOnlyAComplianceAccountActsAsCompliance(t *testing.T) {
	for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleMember, identity.RoleGuest} {
		if (identity.Principal{Role: role}).ActsAsCompliance() {
			t.Errorf("%s acts as compliance", role)
		}
	}
	if !(identity.Principal{Role: identity.RoleCompliance}).ActsAsCompliance() {
		t.Error("a compliance account does not")
	}
	if (identity.Principal{Role: identity.RoleCompliance, KeyID: uuid.NewV7(), Channels: []uuid.UUID{}}).ActsAsCompliance() {
		t.Error("a key limited to channels does")
	}
}

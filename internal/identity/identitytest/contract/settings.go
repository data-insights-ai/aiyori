// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// settingsCases are what a settings.Store holds of the workspace and
// what its changes lock.
var settingsCases = cases{
	{"the workspace starts as the fake's default and keeps every setting", workspaceSettings},
	{"a change of the invitation rule revokes the open invitations of non-admins", openInvites},
	{"a transaction locks the workspace, the enabled admins and an account", locks},
}

func workspaceSettings(t *testing.T, s Store) {
	ctx := t.Context()
	got := must(s.Workspace(ctx))(t)
	if want := identitytest.DefaultWorkspace(); !reflect.DeepEqual(withoutTime(got), withoutTime(want)) {
		t.Errorf("the first workspace %+v, want %+v", got, want)
	}
	w := identity.Workspace{
		Name: "Acme", DefaultLanguage: "de", TimeZone: "Europe/Vienna", ChannelCreation: identity.WhoAdmins, GroupCreation: identity.WhoEveryone,
		Invitations: identity.WhoEveryone, EmojiCreation: identity.WhoAdmins, ServiceAccountCreation: identity.WhoAdmins,
		NotifyAllMembers: 5, EditWindowMinutes: 10, DeleteWindowMinutes: 15,
		MaxUploadSize: 2 << 20, MaxAttachments: 2, LinkPreviews: false, EncryptedChannels: true, UpdatedAt: at(1),
		MCPOAuth: identity.MCPOAuthHosts, MCPOAuthHosts: []string{"claude.ai", "localhost"}, MCPOwnerReading: false,
		DefaultAutonomy: identity.AutonomyPropose, AutonomyHeld: true,
		PollOptions: 4, PollCreation: identity.WhoAdmins,
	}
	if err := s.UpdateWorkspace(ctx, w); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Workspace(ctx))(t); !got.UpdatedAt.Equal(w.UpdatedAt) || !reflect.DeepEqual(withoutTime(got), withoutTime(w)) {
		t.Errorf("stored %+v, want %+v", got, w)
	}
}

// withoutTime is w without its time of change, which a store may return
// in another location, and with an empty host list as nil, which
// PostgreSQL returns as an empty array.
func withoutTime(w identity.Workspace) identity.Workspace {
	w.UpdatedAt = time.Time{}
	if len(w.MCPOAuthHosts) == 0 {
		w.MCPOAuthHosts = nil
	}
	return w
}

func openInvites(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob, cy := person(t, s, "Ada", 1), person(t, s, "Bob", 2), person(t, s, "Cy", 3)
	for _, id := range []identity.User{ada, cy} {
		if err := s.SetUserRole(ctx, id.ID, identity.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetUserDisabled(ctx, cy.ID, new(at(4))); err != nil {
		t.Fatal(err)
	}
	byAdmin := invite(t, s, "a@example.org", &ada.ID, 5, 60)
	byMember := invite(t, s, "b@example.org", &bob.ID, 5, 60)
	byDisabled := invite(t, s, "c@example.org", &cy.ID, 5, 60)
	byOperator := invite(t, s, "o@example.org", nil, 5, 60)
	adminOnly := identity.Invite{
		ID: uuid.NewV7(), Email: "x@example.org", Role: identity.RoleAdmin, TokenHash: handle(), CreatedBy: &bob.ID,
		CreatedAt: at(5), ExpiresAt: at(60), AdminOnly: true,
	}
	if err := s.InsertInvite(ctx, adminOnly); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeOpenInvites(ctx, at(6)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		i       identity.Invite
		revoked bool
	}{
		{"an admin's", byAdmin, false}, {"a member's", byMember, true}, {"a disabled admin's", byDisabled, true},
		{"the operator's", byOperator, true}, {"one that needed an admin", adminOnly, false},
	} {
		if got := must(s.InviteByID(ctx, c.i.ID))(t).RevokedAt != nil; got != c.revoked {
			t.Errorf("%s invitation revoked %v, want %v", c.name, got, c.revoked)
		}
	}
}

func locks(t *testing.T, s Store) {
	ada, bob, cy := person(t, s, "Ada", 1), person(t, s, "Bob", 2), person(t, s, "Cy", 3)
	for _, u := range []identity.User{ada, bob, cy} {
		if err := s.SetUserRole(t.Context(), u.ID, identity.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetUserDisabled(t.Context(), cy.ID, new(at(4))); err != nil {
		t.Fatal(err)
	}
	err := inTx(t, s, func(ctx context.Context, tx Store) error {
		if w := must(tx.WorkspaceForUpdate(ctx))(t); w.Name != identitytest.DefaultWorkspace().Name {
			t.Errorf("the locked workspace %+v", w)
		}
		admins := must(tx.LockAdmins(ctx))(t)
		slices.SortFunc(admins, uuid.UUID.Compare)
		if want := slices.SortedFunc(slices.Values([]uuid.UUID{ada.ID, bob.ID}), uuid.UUID.Compare); !slices.Equal(admins, want) {
			t.Errorf("locked admins %v, want the enabled %v", admins, want)
		}
		return tx.LockUser(ctx, ada.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
}

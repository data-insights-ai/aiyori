// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

func TestSecurityRelevantActionsReachTheAuditLog(t *testing.T) {
	var log audittest.Recorder
	h := newHarness(t, identity.WithAudit(&log))
	admin := h.admin()
	ctx := h.as(admin.Token)
	invite, err := h.invitations.Invite(ctx, "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob, credentialID := h.register(invite.Link, "Bob")
	if _, err := h.login(credentialID, bob.User.Handle); err != nil {
		t.Fatal(err)
	}
	if _, err := h.login([]byte{99}, bob.User.Handle); err == nil {
		t.Fatal("an unknown passkey signed in")
	}
	issued, err := h.keys.CreateMyAPIKey(ctx, identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	steps := []error{
		h.keys.RevokeMyAPIKey(ctx, issued.Key.ID),
		second(h.accounts.DisableUser(ctx, bob.User.ID)),
		second(h.accounts.EnableUser(ctx, bob.User.ID)),
		sessions.New(h.service, h.store).Logout(ctx),
	}
	for i, err := range steps {
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	want := []audit.Action{
		audit.InviteCreated, audit.InviteAccepted, // the bootstrap admin
		audit.InviteCreated, audit.InviteAccepted, audit.SessionSignedIn, audit.SessionSignInFailed,
		audit.APIKeyCreated, audit.APIKeyRevoked, audit.UserDisabled, audit.UserEnabled, audit.SessionSignedOut,
	}
	if got := log.Actions(); !slices.Equal(got, want) {
		t.Errorf("recorded %v, want %v", got, want)
	}
	entries := log.Entries()
	if entries[0].Details["by"] != "operator" || entries[0].Actor != (uuid.UUID{}) {
		t.Errorf("the bootstrap invitation %+v names no operator", entries[0])
	}
	if failed := entries[5]; failed.Outcome != audit.OutcomeFailure || failed.Actor != (uuid.UUID{}) {
		t.Errorf("the failed sign-in %+v", failed)
	}
	created := entries[6]
	if created.Actor != admin.User.ID || created.Details["scopes"] != identity.ScopeIdentityRead || strings.Contains(created.Details["scopes"], issued.Token) {
		t.Errorf("the key's entry %+v", created)
	}
}

func TestAnEntryNamesTheKeyThatActed(t *testing.T) {
	var log audittest.Recorder
	h := newHarness(t, identity.WithAudit(&log))
	admin := h.admin()
	bob := h.member()
	issued, _ := h.keys.CreateMyAPIKey(h.as(admin.Token), identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityAdminWrite}})
	ctx, _ := h.asKeyIn(issued.Token, identity.ScopeIdentityWrite)
	if _, err := h.accounts.DisableUser(ctx, bob.User.ID); err != nil {
		t.Fatal(err)
	}
	last := log.Entries()[len(log.Entries())-1]
	if last.Action != audit.UserDisabled || last.KeyID != issued.Key.ID || last.Target != "users/"+bob.User.ID.String() {
		t.Errorf("recorded %+v", last)
	}
}

func second[T any](_ T, err error) error { return err }

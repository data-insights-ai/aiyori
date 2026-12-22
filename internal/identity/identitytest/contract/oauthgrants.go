// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

func oauthGrants(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceMetadata, 1)
	ada, key := oauthGrant(t, s, c, "Ada", 2)
	bob, bobs := oauthGrant(t, s, c, "Bob", 2)
	if got := must(s.GrantsOfClientByOwner(ctx, c.ID, ada.ID, at(3)))(t); len(got) != 1 || got[0].ID != key.ID {
		t.Errorf("Ada's grants %+v, want hers only", got)
	}
	if got := must(s.GrantsOfClientByOwner(ctx, c.ID, ada.ID, at(700)))(t); len(got) != 0 {
		t.Errorf("Ada's grants after their end %+v", got)
	}
	both := []string{identity.ScopeChatRead, identity.ScopeChatWrite}
	if err := s.SetGrantScopes(ctx, key.ID, both); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGrantOwnerMessageYes(ctx, key.ID, true); err != nil {
		t.Fatal(err)
	}
	notFound(t, "scopes of no grant", s.SetGrantScopes(ctx, uuid.NewV7(), both))
	notFound(t, "the yes of no grant", s.SetGrantOwnerMessageYes(ctx, uuid.NewV7(), true))
	got := must(s.GrantsOfClientByOwner(ctx, c.ID, ada.ID, at(3)))(t)
	if len(got) != 1 || !slices.Equal(got[0].Scopes, both) || !got[0].OwnerMessageYes {
		t.Errorf("Ada's grant after the step-up %+v, want both scopes and the yes", got)
	}
	if live := must(s.LiveGrantsOfUser(ctx, key.UserID, at(3)))(t); !slices.Equal(live, []uuid.UUID{key.ID}) {
		t.Errorf("the account's live grants %v, want %v", live, key.ID)
	}
	if ended := must(s.RevokeGrant(ctx, key.ID, at(4)))(t); ended.ID != key.ID || ended.UserID != key.UserID {
		t.Errorf("the revoked grant %+v", ended)
	}
	_, err := s.RevokeGrant(ctx, key.ID, at(4))
	notFound(t, "revoking it again", err)
	if live := must(s.LiveGrantsOfUser(ctx, key.UserID, at(5)))(t); len(live) != 0 {
		t.Errorf("live grants after the revocation %v", live)
	}
	ended := must(s.RevokeGrantsOfClient(ctx, c.ID, at(5)))(t)
	if len(ended) != 1 || ended[0].ID != bobs.ID || ended[0].UserID != bobs.UserID {
		t.Errorf("the client's ended grants %+v, want Bob's, the one still live", ended)
	}
	if got := must(s.GrantsOfClientByOwner(ctx, c.ID, bob.ID, at(6)))(t); len(got) != 0 {
		t.Errorf("Bob's grants after the client's ended %+v", got)
	}
}

func oauthRegistered(t *testing.T, s Store) {
	ctx := t.Context()
	first := oauthClient(t, s, identity.OAuthSourceRegistered, 1)
	second := oauthClient(t, s, identity.OAuthSourceRegistered, 2)
	oauthClient(t, s, identity.OAuthSourceDynamic, 3)
	if got := must(s.RegisteredOAuthClients(ctx))(t); len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Errorf("registered clients %+v, want the two, oldest first", got)
	}
	changed := first
	changed.Name, changed.RedirectURIs = "Desk", []string{"https://desk.example.org/back"}
	if err := s.UpdateRegisteredOAuthClient(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if got := must(s.OAuthClientByID(ctx, first.ID))(t); got.Name != "Desk" || !slices.Equal(got.RedirectURIs, changed.RedirectURIs) {
		t.Errorf("the changed client %+v", got)
	}
	none := changed
	none.ID = "https://none.example.org/"
	notFound(t, "changing no client", s.UpdateRegisteredOAuthClient(ctx, none))
	if err := s.DeleteRegisteredOAuthClient(ctx, first.ID, at(4)); err != nil {
		t.Fatal(err)
	}
	notFound(t, "deleting no client", s.DeleteRegisteredOAuthClient(ctx, none.ID, at(4)))
	if got := must(s.OAuthClientByID(ctx, first.ID))(t); got.DeletedAt == nil || !got.DeletedAt.Equal(at(4)) {
		t.Errorf("the deleted client %+v, want deleted at 4", got)
	}
	if got := must(s.RegisteredOAuthClients(ctx))(t); len(got) != 1 || got[0].ID != second.ID {
		t.Errorf("registered clients after a deletion %+v, want the second", got)
	}
}

func oauthOwnerAccessStates(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceMetadata, 1)
	ada, key := oauthGrant(t, s, c, "Ada", 2)
	channel, message := uuid.NewV7(), uuid.NewV7()
	waiting := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: key.ID, OwnerID: ada.ID, Kind: identity.OwnerAccessAsked, Scopes: []string{identity.ScopeChatRead},
		Reason: "summarize", State: identity.OwnerAccessWaiting, CreatedAt: at(3),
	}
	offered := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: key.ID, OwnerID: ada.ID, Kind: identity.OwnerAccessMention, Scopes: []string{identity.ScopeChatRead},
		ChannelID: &channel, MessageID: &message, State: identity.OwnerAccessOffered, CreatedAt: at(3),
	}
	for _, a := range []identity.OwnerAccess{waiting, offered} {
		if err := s.InsertOwnerAccess(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(s.OwnerAccessByID(ctx, waiting.ID))(t); got.Reason != "summarize" || got.State != identity.OwnerAccessWaiting {
		t.Errorf("the request %+v", got)
	}
	if n := must(s.WaitingOwnerAccess(ctx, key.ID, at(2)))(t); n != 1 {
		t.Errorf("%d waiting since 2, want 1", n)
	}
	if n := must(s.WaitingOwnerAccess(ctx, key.ID, at(4)))(t); n != 0 {
		t.Errorf("%d waiting since 4, want 0", n)
	}
	if got := must(s.WaitingOwnerAccessOf(ctx, ada.ID, at(2)))(t); len(got) != 1 || got[0].ID != waiting.ID {
		t.Errorf("waiting for Ada %+v, want the request", got)
	}
	if got := must(s.OfferedOwnerAccess(ctx, key.ID, message, at(2)))(t); got.ID != offered.ID {
		t.Errorf("offered by the message %+v", got)
	}
	_, err := s.OfferedOwnerAccess(ctx, key.ID, message, at(4))
	notFound(t, "an offer older than the window", err)
	if owners := must(s.EndOwnerAccessOfKey(ctx, key.ID, at(5)))(t); !slices.Equal(owners, []uuid.UUID{ada.ID}) {
		t.Errorf("ended for %v, want Ada once", owners)
	}
	if owners := must(s.EndOwnerAccessOfKey(ctx, key.ID, at(5)))(t); len(owners) != 0 {
		t.Errorf("ended again for %v", owners)
	}
	for _, a := range []identity.OwnerAccess{waiting, offered} {
		if got := must(s.OwnerAccessByID(ctx, a.ID))(t); got.State != identity.OwnerAccessEnded {
			t.Errorf("%s after its grant ended: %s, want ended", a.Kind, got.State)
		}
	}
	if n := must(s.WaitingOwnerAccess(ctx, key.ID, at(2)))(t); n != 0 {
		t.Errorf("%d waiting after the grant ended", n)
	}
}

func oauthOwnerAccessSweep(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceMetadata, 1)
	ada, key := oauthGrant(t, s, c, "Ada", 2)
	decided, ended, until := at(6), at(5), at(30)
	access := func(state identity.OwnerAccessState) identity.OwnerAccess {
		return identity.OwnerAccess{
			ID: uuid.NewV7(), KeyID: key.ID, OwnerID: ada.ID, Kind: identity.OwnerAccessAsked, Scopes: []string{identity.ScopeChatRead},
			Reason: "summarize", State: state, CreatedAt: at(3),
		}
	}
	live, refused := access(identity.OwnerAccessGranted), access(identity.OwnerAccessRefused)
	over, waiting := access(identity.OwnerAccessEnded), access(identity.OwnerAccessWaiting)
	live.DecidedAt, live.Until = &decided, &until
	refused.DecidedAt = &decided
	over.DecidedAt, over.Until = &decided, &ended
	for _, a := range []identity.OwnerAccess{live, refused, over, waiting} {
		if err := s.InsertOwnerAccess(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if n := must(s.DeleteOverOwnerAccess(ctx, at(2)))(t); n != 0 {
		t.Errorf("%d deleted over at 2, want none", n)
	}
	if n := must(s.DeleteOverOwnerAccess(ctx, at(6)))(t); n != 3 {
		t.Errorf("%d deleted over at 6, want the waiting, the ended and the refused", n)
	}
	if got := must(s.OwnerAccessByID(ctx, live.ID))(t); got.State != identity.OwnerAccessGranted {
		t.Errorf("the delegation still granted %+v, want it kept", got)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
)

var oauthCases = cases{
	{"a request is approved once and its code used once", oauthCode},
	{"a refresh token rotates once and keeps its successor until it is cleared", oauthRefresh},
	{"owner reading is found by its id or the owner's message, and a mention's ends", oauthOwnerAccess},
	{"only unclaimed clients that registered themselves are swept", oauthUnclaimed},
	{"a person's grants for a client are found, changed and ended", oauthGrants},
	{"clients registered in advance are changed, listed and deleted", oauthRegistered},
	{"owner reading waits, is offered by a message and ends with its grant", oauthOwnerAccessStates},
	{"owner reading over goes: waiting and offered made then, refused, ended", oauthOwnerAccessSweep},
}

// oauthClient stores a client of source made at minute.
func oauthClient(t *testing.T, s Store, source identity.OAuthSource, minute int) identity.OAuthClient {
	t.Helper()
	c := identity.OAuthClient{
		ID: "https://tool.example.org/" + uuid.NewV7().String(), Source: source, Name: "Tool",
		RedirectURIs: []string{"https://tool.example.org/back"}, CreatedAt: at(minute), FetchedAt: at(minute),
	}
	save := s.SaveOAuthClient
	if source == identity.OAuthSourceRegistered {
		save = s.InsertOAuthClient
	}
	if err := save(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

// oauthGrant stores a person named name, a service account of theirs and its grant
// for client c, made at minute.
func oauthGrant(t *testing.T, s Store, c identity.OAuthClient, name string, minute int) (identity.User, identity.APIKey) {
	t.Helper()
	ada := person(t, s, name, minute)
	tool := insert(t, s, identity.User{
		ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Tool", Role: identity.RoleMember, Handle: handle(),
		CreatedAt: at(minute), OwnerID: &ada.ID,
	})
	k := identity.APIKey{
		ID: uuid.NewV7(), UserID: tool.ID, Name: "Tool", SecretHash: handle(), Scopes: []string{identity.ScopeChatRead},
		CreatedAt: at(minute), ExpiresAt: at(minute + 600), ClientID: &c.ID,
	}
	if err := s.InsertAPIKey(t.Context(), k); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkOAuthClientGranted(t.Context(), c.ID, at(minute)); err != nil {
		t.Fatal(err)
	}
	return ada, k
}

func oauthCode(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceMetadata, 1)
	ada, key := oauthGrant(t, s, c, "Ada", 2)
	req := oauth.Request{
		ID: uuid.NewV7(), ClientID: c.ID, UserID: ada.ID, RedirectURI: c.RedirectURIs[0], Scopes: []string{identity.ScopeChatRead},
		State: "st", CodeChallenge: string(bytes.Repeat([]byte("c"), 43)), CreatedAt: at(3), ExpiresAt: at(13),
	}
	if err := s.InsertOAuthRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := must(s.OAuthRequestByID(ctx, req.ID))(t); got.UserID != ada.ID || got.State != "st" || got.CodeHash != nil {
		t.Errorf("the request %+v, want Ada's, open", got)
	}
	code := handle()
	if err := s.ApproveOAuthRequest(ctx, req.ID, key.ID, code, at(5), at(4)); err != nil {
		t.Fatal(err)
	}
	notFound(t, "approving it again", s.ApproveOAuthRequest(ctx, req.ID, key.ID, handle(), at(5), at(4)))
	notFound(t, "refusing an approved request", s.DeleteOAuthRequest(ctx, req.ID))
	got := must(s.OAuthRequestByCode(ctx, code))(t)
	if got.ID != req.ID || got.KeyID == nil || *got.KeyID != key.ID || got.UsedAt != nil {
		t.Errorf("the request of the code %+v, want it with the grant, unused", got)
	}
	if err := s.UseOAuthRequest(ctx, req.ID, at(4)); err != nil {
		t.Fatal(err)
	}
	notFound(t, "using the code again", s.UseOAuthRequest(ctx, req.ID, at(4)))
	if n := must(s.DeleteExpiredOAuthRequests(ctx, at(6)))(t); n != 1 {
		t.Errorf("%d requests swept after the code's end, want 1", n)
	}
}

func oauthRefresh(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceDynamic, 1)
	_, key := oauthGrant(t, s, c, "Ada", 2)
	if got := must(s.Admission(ctx, key.UserID, &key.ID, nil))(t); got.Key == nil || got.Key.ClientID == nil || *got.Key.ClientID != c.ID {
		t.Errorf("the admission of a grant %+v, want it named a grant of the client", got.Key)
	}
	family := identity.OAuthRefreshFamily{Hash: handle(), KeyID: key.ID, ClientID: c.ID, CreatedAt: at(3), ExpiresAt: at(100), CurrentHash: handle()}
	if err := s.InsertOAuthRefreshFamily(ctx, family); err != nil {
		t.Fatal(err)
	}
	access := identity.OAuthToken{Hash: handle(), KeyID: key.ID, ClientID: c.ID, CreatedAt: at(3), ExpiresAt: at(63)}
	if err := s.InsertOAuthToken(ctx, access); err != nil {
		t.Fatal(err)
	}
	next, successor := handle(), []byte("sealed answer")
	if err := s.RotateOAuthRefreshFamily(ctx, family.Hash, family.CurrentHash, at(4), next, successor); err != nil {
		t.Fatal(err)
	}
	notFound(t, "rotating from the same token again", s.RotateOAuthRefreshFamily(ctx, family.Hash, family.CurrentHash, at(5), handle(), []byte("other")))
	notFound(t, "rotating an unknown family", s.RotateOAuthRefreshFamily(ctx, handle(), next, at(5), handle(), nil))
	got := must(s.OAuthRefreshFamilyByHash(ctx, family.Hash))(t)
	if !bytes.Equal(got.CurrentHash, next) || !bytes.Equal(got.PreviousHash, family.CurrentHash) || got.PreviousUsedAt == nil ||
		!got.PreviousUsedAt.Equal(at(4)) || !bytes.Equal(got.Successor, successor) || got.KeyID != key.ID || got.ClientID != c.ID {
		t.Errorf("the rotated family %+v, want the next token current and the first previous, used at 4 with its answer", got)
	}
	if n := must(s.ClearOAuthRefreshPrevious(ctx, at(4)))(t); n != 0 {
		t.Errorf("%d previous tokens cleared at their use, want none", n)
	}
	if n := must(s.ClearOAuthRefreshPrevious(ctx, at(5)))(t); n != 1 {
		t.Errorf("%d previous tokens cleared after the use, want 1", n)
	}
	got = must(s.OAuthRefreshFamilyByHash(ctx, family.Hash))(t)
	if got.PreviousHash != nil || got.PreviousUsedAt != nil || got.Successor != nil || !bytes.Equal(got.CurrentHash, next) {
		t.Errorf("the family after the clearing %+v, want only its current token", got)
	}
	if n := must(s.DeleteExpiredOAuthTokens(ctx, at(70)))(t); n != 1 {
		t.Errorf("%d tokens swept at 70, want the grant's access token", n)
	}
	if gone := must(s.DeleteExpiredOAuthRefreshFamilies(ctx, at(70)))(t); len(gone) != 0 {
		t.Errorf("families swept at 70 %v, want the grant's kept until its end", gone)
	}
	if err := s.DeleteOAuthTokensOfKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.OAuthRefreshFamilyByHash(ctx, family.Hash)
	notFound(t, "a family of an ended grant", err)

	ended := identity.OAuthRefreshFamily{Hash: handle(), KeyID: key.ID, ClientID: c.ID, CreatedAt: at(3), ExpiresAt: at(100), CurrentHash: handle()}
	if err := s.InsertOAuthRefreshFamily(ctx, ended); err != nil {
		t.Fatal(err)
	}
	if gone := must(s.DeleteExpiredOAuthRefreshFamilies(ctx, at(100)))(t); len(gone) != 1 || gone[0] != key.ID {
		t.Errorf("families swept at the grant's end %v, want its family", gone)
	}
}

func oauthOwnerAccess(t *testing.T, s Store) {
	ctx := t.Context()
	c := oauthClient(t, s, identity.OAuthSourceMetadata, 1)
	ada, key := oauthGrant(t, s, c, "Ada", 2)
	channel, message, decided, until := uuid.NewV7(), uuid.NewV7(), at(4), at(30)
	asked := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: key.ID, OwnerID: ada.ID, Kind: identity.OwnerAccessAsked, Scopes: []string{identity.ScopeChatRead},
		Channels: []uuid.UUID{channel}, Reason: "summarize", State: identity.OwnerAccessWaiting, CreatedAt: at(3),
	}
	mention := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: key.ID, OwnerID: ada.ID, Kind: identity.OwnerAccessMention, Scopes: []string{identity.ScopeChatRead},
		ChannelID: &channel, MessageID: &message, State: identity.OwnerAccessGranted, CreatedAt: at(3), DecidedAt: &decided, Until: &until,
	}
	for _, a := range []identity.OwnerAccess{asked, mention} {
		if err := s.InsertOwnerAccess(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.GrantedOwnerAccess(ctx, key.ID, asked.ID, at(5))
	notFound(t, "a request still waiting", err)
	granted := asked
	granted.State, granted.DecidedAt, granted.Until = identity.OwnerAccessGranted, &decided, &until
	notFound(t, "moving it from a state it is not in", s.MoveOwnerAccess(ctx, granted, identity.OwnerAccessOffered, at(0)))
	if err := s.MoveOwnerAccess(ctx, granted, identity.OwnerAccessWaiting, at(0)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GrantedOwnerAccess(ctx, key.ID, asked.ID, at(5)))(t); got.ID != asked.ID || len(got.Channels) != 1 {
		t.Errorf("by its id %+v, want the request with its channel", got)
	}
	if got := must(s.GrantedOwnerAccess(ctx, key.ID, message, at(5)))(t); got.ID != mention.ID {
		t.Errorf("by the owner's message %+v, want the mention", got)
	}
	_, err = s.GrantedOwnerAccess(ctx, key.ID, asked.ID, at(31))
	notFound(t, "after its end", err)
	if err := s.EndMentionAccess(ctx, []uuid.UUID{key.ID}, channel, ada.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	_, err = s.GrantedOwnerAccess(ctx, key.ID, message, at(7))
	notFound(t, "a mention the tool answered", err)
	if _, err := s.GrantedOwnerAccess(ctx, key.ID, asked.ID, at(7)); err != nil {
		t.Errorf("a request beside the answered mention: %v, want it still granted", err)
	}
}

func oauthUnclaimed(t *testing.T, s Store) {
	ctx := t.Context()
	unclaimed := oauthClient(t, s, identity.OAuthSourceDynamic, 1)
	claimed := oauthClient(t, s, identity.OAuthSourceDynamic, 1)
	oauthGrant(t, s, claimed, "Ada", 2)
	registered := oauthClient(t, s, identity.OAuthSourceRegistered, 1)
	recent := oauthClient(t, s, identity.OAuthSourceMetadata, 20)
	if n := must(s.DeleteUnclaimedOAuthClients(ctx, at(10)))(t); n != 1 {
		t.Errorf("%d clients swept, want only the unclaimed one", n)
	}
	_, err := s.OAuthClientByID(ctx, unclaimed.ID)
	notFound(t, "the unclaimed client", err)
	for _, c := range []identity.OAuthClient{claimed, registered, recent} {
		if _, err := s.OAuthClientByID(ctx, c.ID); err != nil {
			t.Errorf("client %s (%s) after the sweep: %v", c.ID, c.Source, err)
		}
	}
}

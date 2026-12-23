// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// link stores a link of userID through p for subject, made at minute.
func link(t *testing.T, s Store, userID uuid.UUID, p signon.SignOnProvider, subject string, minute int) identity.SignOnLink {
	t.Helper()
	l := identity.SignOnLink{ID: uuid.NewV7(), UserID: userID, ProviderID: p.ID, Issuer: p.Issuer, Subject: subject, CreatedAt: At(minute)}
	if err := s.InsertSignOnLink(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	return l
}

func linkIDs(links []identity.SignOnLink) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(links))
	for _, l := range links {
		out = append(out, l.ID)
	}
	return out
}

func links(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	p, other := oidc(t, s, "ID", "https://id.example", "aiyori"), oidc(t, s, "Other", "https://id.example", "other")
	waiting := samlWaiting(t, s)
	second, first := link(t, s, ada.ID, other, "ada", 4), link(t, s, ada.ID, p, "ada", 3)
	unusable := link(t, s, ada.ID, waiting, "ada", 5)
	err := s.InsertSignOnLink(ctx, identity.SignOnLink{ID: uuid.NewV7(), UserID: bob.ID, ProviderID: p.ID, Subject: "ada", CreatedAt: At(6)})
	if !errors.Is(err, identity.ErrSignOnTaken) {
		t.Errorf("a subject linked twice: %v, want ErrSignOnTaken", err)
	}
	got := Must(s.SignOnLinkBySubject(ctx, p.ID, "ada"))(t)
	if got.ID != first.ID || got.UserID != ada.ID || got.ProviderID != p.ID || got.Issuer != p.Issuer ||
		got.Subject != "ada" || !got.CreatedAt.Equal(At(3)) || got.LastUsedAt != nil {
		t.Errorf("by its provider: %+v", got)
	}
	_, err = s.SignOnLinkBySubject(ctx, p.ID, "bob")
	NotFound(t, "an unknown subject", err)
	if got := linkIDs(Must(s.SignOnLinksOfUser(ctx, ada.ID))(t)); !slices.Equal(got, []uuid.UUID{first.ID, second.ID, unusable.ID}) {
		t.Errorf("ada's links %v, want oldest first", got)
	}
	if got := linkIDs(Must(s.UsableSignOnLinksOfUser(ctx, ada.ID))(t)); !slices.Equal(got, []uuid.UUID{first.ID, second.ID}) {
		t.Errorf("ada's usable links %v, want those whose provider has an issuer", got)
	}
	if err := s.TouchSignOnLink(ctx, first.ID, At(7)); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SignOnLinkBySubject(ctx, p.ID, "ada"))(t); got.LastUsedAt == nil || !got.LastUsedAt.Equal(At(7)) {
		t.Errorf("touched: %v", got.LastUsedAt)
	}
}

func linkRemoval(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	p, other := oidc(t, s, "ID", "https://id.example", "aiyori"), oidc(t, s, "Other", "https://other.example", "aiyori")
	mine := link(t, s, ada.ID, p, "ada", 3)
	link(t, s, bob.ID, p, "bob", 4)
	kept := link(t, s, bob.ID, other, "bob", 5)
	NotFound(t, "another's link removed", s.DeleteSignOnLink(ctx, mine.ID, bob.ID))
	if err := s.DeleteSignOnLink(ctx, mine.ID, ada.ID); err != nil {
		t.Fatal(err)
	}
	NotFound(t, "a removed link removed again", s.DeleteSignOnLink(ctx, mine.ID, ada.ID))
	if n := Must(s.CountSignOnLinksOfProvider(ctx, p.ID))(t); n != 1 {
		t.Errorf("the provider's links %d, want 1", n)
	}
	if n := Must(s.DeleteSignOnLinksOfProvider(ctx, p.ID))(t); n != 1 {
		t.Errorf("removed %d, want 1", n)
	}
	if got := linkIDs(Must(s.SignOnLinksOfUser(ctx, bob.ID))(t)); !slices.Equal(got, []uuid.UUID{kept.ID}) {
		t.Errorf("bob's links %v, want the other provider's", got)
	}
}

// signOnSession stores a live session that l started in provider session
// sid.
func signOnSession(t *testing.T, s Store, l identity.SignOnLink, sid string, minute int) identity.Session {
	t.Helper()
	x := identity.Session{
		ID: uuid.NewV7(), TokenHash: Handle(), UserID: l.UserID, CreatedAt: At(minute), LastSeenAt: At(minute), ExpiresAt: At(minute).Add(24 * time.Hour),
		SignOnProvider: &l.ProviderID, SignOnLink: &l.ID, SignOnSIDHash: identity.SIDHash(sid),
	}
	if err := s.InsertSession(t.Context(), x); err != nil {
		t.Fatal(err)
	}
	return x
}

func signOnSessions(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	p, other := oidc(t, s, "ID", "https://id.example", "aiyori"), oidc(t, s, "Other", "https://other.example", "aiyori")
	adas, bobs, elsewhere := link(t, s, ada.ID, p, "ada", 3), link(t, s, bob.ID, p, "bob", 3), link(t, s, ada.ID, other, "ada", 3)
	first, second := signOnSession(t, s, adas, "sid-1", 4), signOnSession(t, s, adas, "sid-2", 5)
	bobsSession, otherSession := signOnSession(t, s, bobs, "sid-1", 6), signOnSession(t, s, elsewhere, "sid-1", 7)
	passkeys := session(t, s, ada.ID, nil, 8)
	got := sessionIDs(Must(s.EndSignOnSessions(ctx, signon.SignOnSessions{ProviderID: p.ID, Subject: "ada", SIDHash: identity.SIDHash("sid-2")}, At(9)))(t))
	if !slices.Equal(got, []uuid.UUID{second.ID}) {
		t.Errorf("by subject and sid %v, want %v", got, second.ID)
	}
	got = sessionIDs(Must(s.EndSignOnSessions(ctx, signon.SignOnSessions{ProviderID: p.ID, SIDHash: identity.SIDHash("sid-1")}, At(10)))(t))
	slices.SortFunc(got, uuid.UUID.Compare)
	if want := slices.SortedFunc(slices.Values([]uuid.UUID{first.ID, bobsSession.ID}), uuid.UUID.Compare); !slices.Equal(got, want) {
		t.Errorf("by sid %v, want %v", got, want)
	}
	again := signOnSession(t, s, adas, "sid-3", 11)
	ended := Must(s.EndLinkSessions(ctx, adas.ID, At(12)))(t)
	if len(ended) != 1 || ended[0].ID != again.ID || ended[0].UserID != ada.ID {
		t.Errorf("the link's %+v, want %v", ended, again.ID)
	}
	if got := sessionIDs(Must(s.EndProviderSessions(ctx, other.ID, At(13)))(t)); !slices.Equal(got, []uuid.UUID{otherSession.ID}) {
		t.Errorf("the other provider's %v, want %v", got, otherSession.ID)
	}
	if got := sessionIDs(Must(s.SessionsOfUser(ctx, ada.ID, At(14), time.Time{}))(t)); !slices.Equal(got, []uuid.UUID{passkeys.ID}) {
		t.Errorf("ada's live sessions %v, want the passkey's", got)
	}
}

func providerRemoval(t *testing.T, s Store) {
	ctx := t.Context()
	p, other := oidc(t, s, "ID", "https://id.example", "aiyori"), oidc(t, s, "Other", "https://other.example", "aiyori")
	waiting := samlWaiting(t, s)
	withPasskey, withOther, onlyThis := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2), Person(t, s, "Pat", 3)
	disabled, onlyWaiting := Person(t, s, "Dan", 4), Person(t, s, "Wes", 5)
	passkey(t, s, withPasskey.ID, "laptop", 6)
	for _, u := range []identity.User{withPasskey, withOther, onlyThis, disabled, onlyWaiting} {
		link(t, s, u.ID, p, u.DisplayName, 7)
	}
	link(t, s, withOther.ID, other, "bob", 8)
	link(t, s, onlyWaiting.ID, waiting, "wes", 8)
	if err := s.SetUserDisabled(ctx, disabled.ID, new(At(9))); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SignOnProviderRemoval(ctx, p.ID))(t); got.Links != 5 || got.PeopleWithoutWayIn != 2 {
		t.Errorf("removal %+v, want 5 links and pat and wes without a way in", got)
	}
	// Under SSO only a member's passkey is no way in.
	if err := s.UpdateSignOnRules(ctx, identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SignOnProviderRemoval(ctx, p.ID))(t); got.PeopleWithoutWayIn != 3 {
		t.Errorf("under SSO only %+v, want ada too", got)
	}
	if err := s.SetUserRole(ctx, withPasskey.ID, identity.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SignOnProviderRemoval(ctx, p.ID))(t); got.PeopleWithoutWayIn != 3 {
		t.Errorf("an admin's passkey under SSO only %+v, want it no way in but for an emergency account", got)
	}
	if err := s.SetEmergencyAccounts(ctx, []uuid.UUID{withPasskey.ID}, At(10)); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SignOnProviderRemoval(ctx, p.ID))(t); got.PeopleWithoutWayIn != 2 {
		t.Errorf("an emergency account's passkey under SSO only %+v, want it a way in", got)
	}
	gia := newPerson("Gia", 6)
	gia.Role = identity.RoleGuest
	if err := s.InsertUser(ctx, gia); err != nil {
		t.Fatal(err)
	}
	passkey(t, s, gia.ID, "phone", 7)
	link(t, s, gia.ID, p, "gia", 8)
	if got := Must(s.SignOnProviderRemoval(ctx, p.ID))(t); got.Links != 6 || got.PeopleWithoutWayIn != 2 {
		t.Errorf("with a guest who has a passkey %+v, want 6 links and the guest let in", got)
	}
}

func signOnRules(t *testing.T, s Store) {
	ctx := t.Context()
	if got := Must(s.SignOnRules(ctx))(t); got.SSOOnly {
		t.Error("the first rules have SSO only")
	}
	if err := s.UpdateSignOnRules(ctx, identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	err := inTx(t, s, func(ctx context.Context, tx Store) error {
		if got := Must(tx.ShareSignOnRules(ctx))(t); !got.SSOOnly {
			t.Error("shared rules without SSO only")
		}
		if got := Must(tx.LockSignOnRules(ctx))(t); !got.SSOOnly {
			t.Error("locked rules without SSO only")
		}
		return tx.LockSignOnIssuers(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// sessionsCases are what an identity.Store holds of sessions and of what
// a request is admitted with.
var sessionsCases = cases{
	{"a session is found by id and token; touched, it moves up the list", sessionLookups},
	{"a session is revoked by its account only, once; all of an account's at once", sessionRevocation},
	{"an admission reads the account with its guest term and its own key and session", admissions},
}

func sessionLookups(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	older, newer := session(t, s, ada.ID, nil, 2), session(t, s, ada.ID, nil, 3)
	expired := identity.Session{ID: uuid.NewV7(), TokenHash: handle(), UserID: ada.ID, CreatedAt: at(0), LastSeenAt: at(0), ExpiresAt: at(4)}
	if err := s.InsertSession(ctx, expired); err != nil {
		t.Fatal(err)
	}
	got := must(s.SessionByTokenHash(ctx, older.TokenHash))(t)
	if got.ID != older.ID || got.UserAgent != "Browser" || !got.ExpiresAt.Equal(older.ExpiresAt) || got.Revoked {
		t.Errorf("by token: %+v", got)
	}
	_, err := s.SessionByTokenHash(ctx, handle())
	notFound(t, "an unknown token", err)
	_, err = s.SessionByID(ctx, uuid.NewV7())
	notFound(t, "an unknown session", err)
	if got := sessionIDs(must(s.SessionsOfUser(ctx, ada.ID, at(5), time.Time{}))(t)); !slices.Equal(got, []uuid.UUID{newer.ID, older.ID}) {
		t.Errorf("live sessions %v, want the most recently used first", got)
	}
	if err := s.TouchSession(ctx, older.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	if got := sessionIDs(must(s.SessionsOfUser(ctx, ada.ID, at(7), at(3)))(t)); !slices.Equal(got, []uuid.UUID{older.ID}) {
		t.Errorf("used after the newer one %v, want the touched one alone", got)
	}
	if got := must(s.SessionByID(ctx, older.ID))(t); !got.LastSeenAt.Equal(at(6)) {
		t.Errorf("touched: %v", got.LastSeenAt)
	}
	if got := sessionIDs(must(s.SessionsOfUser(ctx, ada.ID, at(7), time.Time{}))(t)); !slices.Equal(got, []uuid.UUID{older.ID, newer.ID}) {
		t.Errorf("after a touch %v", got)
	}
}

func sessionRevocation(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	a1, a2, b := session(t, s, ada.ID, nil, 3), session(t, s, ada.ID, nil, 4), session(t, s, bob.ID, nil, 5)
	notFound(t, "another's session revoked", s.RevokeSession(ctx, a1.ID, bob.ID, at(6)))
	if err := s.RevokeSession(ctx, a1.ID, ada.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	notFound(t, "a revoked session revoked again", s.RevokeSession(ctx, a1.ID, ada.ID, at(7)))
	if !must(s.SessionByID(ctx, a1.ID))(t).Revoked {
		t.Error("not revoked")
	}
	if err := s.RevokeSessionsOfUser(ctx, ada.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.SessionsOfUser(ctx, ada.ID, at(9), time.Time{}))(t); len(got) != 0 || !must(s.SessionByID(ctx, a2.ID))(t).Revoked {
		t.Errorf("ada's sessions after revoking all: %+v", got)
	}
	if got := sessionIDs(must(s.SessionsOfUser(ctx, bob.ID, at(9), time.Time{}))(t)); !slices.Equal(got, []uuid.UUID{b.ID}) {
		t.Errorf("bob's sessions %v", got)
	}
}

func admissions(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	mine, theirs := session(t, s, ada.ID, nil, 3), session(t, s, bob.ID, nil, 4)
	key := apiKey(t, s, ada.ID, 5)
	got := must(s.Admission(ctx, ada.ID, &key.ID, &mine.ID))(t)
	if got.User.ID != ada.ID || got.GuestEnds != nil || got.Key == nil || got.Key.ID != key.ID || got.Session == nil || got.Session.ID != mine.ID {
		t.Errorf("ada with her key and session: %+v", got)
	}
	got = must(s.Admission(ctx, ada.ID, nil, &theirs.ID))(t)
	if got.Key != nil || got.Session != nil {
		t.Errorf("ada with bob's session: %+v", got)
	}
	ends := at(60 * 24)
	if err := s.AdmitGuest(ctx, identity.Guest{UserID: bob.ID, ExpiresAt: ends, InvitedBy: &ada.ID, CreatedAt: at(6)}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Admission(ctx, bob.ID, nil, nil))(t); got.GuestEnds == nil || !got.GuestEnds.Equal(ends) {
		t.Errorf("a guest's term: %+v", got)
	}
	_, err := s.Admission(ctx, uuid.NewV7(), nil, nil)
	notFound(t, "an unknown account admitted", err)
}

// apiKey stores a key of userID created at minute, valid for a year.
func apiKey(t *testing.T, s Store, userID uuid.UUID, minute int) identity.APIKey {
	t.Helper()
	k := identity.APIKey{
		ID: uuid.NewV7(), UserID: userID, Name: "key", SecretHash: handle(), Scopes: []string{identity.ScopeIdentityRead},
		CreatedAt: at(minute), ExpiresAt: at(minute).Add(365 * 24 * time.Hour),
	}
	if err := s.InsertAPIKey(t.Context(), k); err != nil {
		t.Fatal(err)
	}
	return k
}

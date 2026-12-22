// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// serviceAccountsCases are what a externalagents.Store holds of keys
// and assistants, and of people's own service accounts.
var serviceAccountsCases = cases{
	{"a key keeps what it was made with; an account's live keys are listed newest first", keyListing},
	{"a key is revoked by its account only, once; all of an account's at once", keyRevocation},
	{"a key's limits come without its secret, name and uses", keyLimits},
	{"a run's key goes when the run ends or its time is up", runKeys},
	{"an assistant's name and initials change, no one else's", assistantProfile},
	{"a person's own service accounts, disabled too, in the order made; no one else's, no assistant", ownedServiceAccounts},
}

func keyListing(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	older := apiKey(t, s, ada.ID, 3)
	run, channel := uuid.NewV7(), uuid.NewV7()
	newer := identity.APIKey{
		ID: uuid.NewV7(), UserID: ada.ID, Name: "run", SecretHash: handle(), Scopes: []string{
			identity.ScopeChatRead, identity.ScopeChatWrite,
		}, Channels: []uuid.UUID{channel},
		CreatedBy: &bob.ID, CreatedAt: at(4), ExpiresAt: at(60), RunID: &run,
	}
	if err := s.InsertAPIKey(ctx, newer); err != nil {
		t.Fatal(err)
	}
	expired := identity.APIKey{
		ID: uuid.NewV7(), UserID: ada.ID, Name: "old", SecretHash: handle(), Scopes: []string{identity.ScopeChatRead}, CreatedAt: at(5), ExpiresAt: at(6),
	}
	if err := s.InsertAPIKey(ctx, expired); err != nil {
		t.Fatal(err)
	}
	apiKey(t, s, bob.ID, 7)
	got := must(s.APIKeyByID(ctx, newer.ID))(t)
	if got.UserID != ada.ID || got.Name != "run" || string(got.SecretHash) != string(newer.SecretHash) || !slices.Equal(got.Scopes, newer.Scopes) ||
		!slices.Equal(got.Channels, newer.Channels) || got.CreatedBy == nil || *got.CreatedBy != bob.ID || !got.CreatedAt.Equal(at(4)) ||
		!got.ExpiresAt.Equal(at(60)) || got.RunID == nil || *got.RunID != run || got.Revoked || got.LastUsedAt != nil {
		t.Errorf("by id: %+v", got)
	}
	if got := must(s.APIKeyByID(ctx, older.ID))(t); got.Channels != nil || got.CreatedBy != nil || got.RunID != nil {
		t.Errorf("a key for every channel: %+v", got)
	}
	_, err := s.APIKeyByID(ctx, uuid.NewV7())
	notFound(t, "an unknown key", err)
	if got := keyIDs(must(s.APIKeysOfUser(ctx, ada.ID, at(10)))(t)); !slices.Equal(got, []uuid.UUID{newer.ID, older.ID}) {
		t.Errorf("ada's live keys %v, want %v", got, []uuid.UUID{newer.ID, older.ID})
	}
	if err := s.TouchAPIKey(ctx, older.ID, at(11)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.APIKeyByID(ctx, older.ID))(t); got.LastUsedAt == nil || !got.LastUsedAt.Equal(at(11)) {
		t.Errorf("touched: %v", got.LastUsedAt)
	}
}

func keyLimits(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	key := identity.APIKey{
		ID: uuid.NewV7(), UserID: ada.ID, Name: "cli", SecretHash: handle(), Scopes: []string{identity.ScopeChatRead},
		Channels: []uuid.UUID{uuid.NewV7()}, CreatedBy: &ada.ID, CreatedAt: at(2), ExpiresAt: at(60),
	}
	if err := s.InsertAPIKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchAPIKey(ctx, key.ID, at(3)); err != nil {
		t.Fatal(err)
	}
	want := identity.APIKey{ID: key.ID, UserID: ada.ID, Scopes: key.Scopes, Channels: key.Channels, ExpiresAt: at(60)}
	got := must(s.APIKeyLimits(ctx, key.ID))(t)
	if !sameLimits(got, want) {
		t.Errorf("limits: %+v, want %+v", got, want)
	}
	if err := s.RevokeAPIKey(ctx, key.ID, ada.ID, at(4)); err != nil {
		t.Fatal(err)
	}
	want.Revoked = true
	if got := must(s.APIKeyLimits(ctx, key.ID))(t); !sameLimits(got, want) {
		t.Errorf("revoked: %+v", got)
	}
	_, err := s.APIKeyLimits(ctx, uuid.NewV7())
	notFound(t, "an unknown key's limits", err)
}

// sameLimits compares keys field by field: a key's times and slices do not
// compare with ==.
func sameLimits(a, b identity.APIKey) bool {
	return a.ID == b.ID && a.UserID == b.UserID && slices.Equal(a.Scopes, b.Scopes) && slices.Equal(a.Channels, b.Channels) &&
		a.ExpiresAt.Equal(b.ExpiresAt) && a.Revoked == b.Revoked && a.Name == b.Name && a.SecretHash == nil &&
		a.CreatedBy == nil && a.CreatedAt.IsZero() && a.LastUsedAt == nil && a.RunID == nil
}

func keyRevocation(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	a1, a2, b := apiKey(t, s, ada.ID, 3), apiKey(t, s, ada.ID, 4), apiKey(t, s, bob.ID, 5)
	notFound(t, "another's key revoked", s.RevokeAPIKey(ctx, a1.ID, bob.ID, at(6)))
	if err := s.RevokeAPIKey(ctx, a1.ID, ada.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	notFound(t, "a revoked key revoked again", s.RevokeAPIKey(ctx, a1.ID, ada.ID, at(7)))
	if !must(s.APIKeyByID(ctx, a1.ID))(t).Revoked {
		t.Error("not revoked")
	}
	if got := keyIDs(must(s.APIKeysOfUser(ctx, ada.ID, at(8)))(t)); !slices.Equal(got, []uuid.UUID{a2.ID}) {
		t.Errorf("live after one revocation %v", got)
	}
	if got := must(s.RevokeAPIKeysOfUser(ctx, ada.ID, at(9)))(t); !slices.Equal(got, []uuid.UUID{a2.ID}) {
		t.Errorf("keys revoked with all of ada's %v, want the one still live", got)
	}
	if got := must(s.APIKeysOfUser(ctx, ada.ID, at(10)))(t); len(got) != 0 {
		t.Errorf("ada's keys after revoking all: %v", keyIDs(got))
	}
	if got := keyIDs(must(s.APIKeysOfUser(ctx, bob.ID, at(10)))(t)); !slices.Equal(got, []uuid.UUID{b.ID}) {
		t.Errorf("bob's keys %v", got)
	}
}

func runKeys(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	runKey := func(run uuid.UUID, expires int) identity.APIKey {
		k := identity.APIKey{
			ID: uuid.NewV7(), UserID: ada.ID, Name: "run", SecretHash: handle(), Scopes: []string{identity.ScopeChatRead},
			CreatedAt: at(2), ExpiresAt: at(expires), RunID: &run,
		}
		if err := s.InsertAPIKey(ctx, k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	ended, crashed, running := runKey(uuid.NewV7(), 10), runKey(uuid.NewV7(), 10), runKey(uuid.NewV7(), 60)
	plain := apiKey(t, s, ada.ID, 3)
	if got := must(s.DeleteRunKey(ctx, *ended.RunID))(t); got.ID != ended.ID || got.UserID != ada.ID {
		t.Errorf("deleted %+v, want %v", got, ended.ID)
	}
	_, err := s.DeleteRunKey(ctx, *ended.RunID)
	notFound(t, "an ended run's key deleted again", err)
	if got := must(s.DeleteExpiredRunKeys(ctx, at(9)))(t); len(got) != 0 {
		t.Errorf("deleted before their time: %v", keyIDs(got))
	}
	got := must(s.DeleteExpiredRunKeys(ctx, at(10)))(t)
	if len(got) != 1 || got[0].ID != crashed.ID || got[0].UserID != ada.ID || got[0].RunID == nil || *got[0].RunID != *crashed.RunID {
		t.Errorf("expired %+v, want %v", got, crashed.ID)
	}
	for _, k := range []identity.APIKey{running, plain} {
		if _, err := s.APIKeyByID(ctx, k.ID); err != nil {
			t.Errorf("key %v: %v", k.ID, err)
		}
	}
	_, err = s.APIKeyByID(ctx, crashed.ID)
	notFound(t, "a crashed run's key", err)
}

func assistantProfile(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	bot := assistant(t, s, "Bot", ada.ID, nil, 2)
	if err := s.SetAssistantProfile(ctx, bot.ID, "Support", "SU"); err != nil {
		t.Fatal(err)
	}
	if got := must(s.UserByID(ctx, bot.ID))(t); got.DisplayName != "Support" || got.Initials != "SU" {
		t.Errorf("the assistant: %+v", got)
	}
	notFound(t, "a person's profile as an assistant's", s.SetAssistantProfile(ctx, ada.ID, "Ada", "AD"))
	notFound(t, "an unknown assistant", s.SetAssistantProfile(ctx, uuid.NewV7(), "X", "X"))
}

func keyIDs(keys []identity.APIKey) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(keys))
	for _, k := range keys {
		out = append(out, k.ID)
	}
	return out
}

func ownedServiceAccounts(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	grok, claude := ownServiceAccount(t, s, "Grok", ada.ID, 3), ownServiceAccount(t, s, "Claude", ada.ID, 4)
	ownServiceAccount(t, s, "Theirs", bob.ID, 5)
	assistant(t, s, "Helper", ada.ID, &ada.ID, 6)
	err := s.SetUserDisabled(ctx, claude.ID, new(at(7)))
	if err != nil {
		t.Fatal(err)
	}
	got := must(s.ServiceAccountsOwnedBy(ctx, ada.ID))(t)
	ids := make([]uuid.UUID, len(got))
	for i, u := range got {
		ids[i] = u.ID
	}
	if !slices.Equal(ids, []uuid.UUID{grok.ID, claude.ID}) || got[0].OwnerID == nil || *got[0].OwnerID != ada.ID || !got[1].Disabled {
		t.Errorf("Ada's service accounts %+v, want Grok and the disabled Claude, in the order made", got)
	}
	if got := must(s.ServiceAccountsOwnedBy(ctx, ada.ID, bob.ID))(t); len(got) != 3 || *got[2].OwnerID != bob.ID {
		t.Errorf("Ada's and Bob's service accounts %+v, want three, Bob's last", got)
	}
	if got := must(s.ServiceAccountsOwnedBy(ctx))(t); len(got) != 0 {
		t.Errorf("nobody's service accounts: %+v", got)
	}
}

// ownServiceAccount stores a person's own service account named name.
func ownServiceAccount(t *testing.T, s Store, name string, owner uuid.UUID, minute int) identity.User {
	t.Helper()
	return insert(t, s, identity.User{
		ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: name, Role: identity.RoleMember,
		Handle: handle(), CreatedAt: at(minute), CreatedBy: &owner, OwnerID: &owner,
	})
}

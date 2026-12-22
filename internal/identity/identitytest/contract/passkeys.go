// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// passkeysCases are what a passkeys.Store holds of passkeys.
var passkeysCases = cases{
	{"an account's passkeys are listed by creation; a use renews one", passkeyUse},
	{"a passkey is locked and deleted by its account only", passkeyRemoval},
	{"removing a passkey ends the live sessions it started", passkeySessions},
}

// passkey stores a passkey of userID created at minute.
func passkey(t *testing.T, s Store, userID uuid.UUID, name string, minute int) identity.Passkey {
	t.Helper()
	credential := identity.Credential{ID: []byte(name + "-" + uuid.NewV7().String()), Data: []byte(`{"sign":0}`)}
	p := identity.Passkey{ID: uuid.NewV7(), UserID: userID, Credential: credential, Name: name, CreatedAt: At(minute)}
	if err := s.InsertPasskey(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

// inTx runs fn in a transaction of s.
func inTx(t *testing.T, s Store, fn func(ctx context.Context, tx Store) error) error {
	t.Helper()
	return s.InTx(t.Context(), func(ctx context.Context, tx identity.Store) error {
		full, ok := tx.(Store)
		if !ok {
			t.Fatalf("the transaction's store %T holds no contract", tx)
		}
		return fn(ctx, full)
	})
}

func passkeyUse(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	second, first := passkey(t, s, ada.ID, "phone", 4), passkey(t, s, ada.ID, "laptop", 3)
	passkey(t, s, bob.ID, "tablet", 5)
	got := Must(s.PasskeysOfUser(ctx, ada.ID))(t)
	if len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID || got[0].Name != "laptop" || got[0].LastUsedAt != nil ||
		!bytes.Equal(got[0].Credential.ID, first.Credential.ID) || !got[0].CreatedAt.Equal(At(3)) {
		t.Errorf("ada's passkeys %+v", got)
	}
	if err := s.UpdatePasskeyUse(ctx, first.Credential.ID, []byte(`{"sign":1}`), At(6)); err != nil {
		t.Fatal(err)
	}
	used := Must(s.PasskeysOfUser(ctx, ada.ID))(t)[0]
	if !strings.Contains(string(used.Credential.Data), `1`) || used.LastUsedAt == nil || !used.LastUsedAt.Equal(At(6)) {
		t.Errorf("after a use: %+v", used)
	}
	NotFound(t, "an unknown credential used", s.UpdatePasskeyUse(ctx, []byte("unknown"), []byte(`{}`), At(7)))
}

func passkeyRemoval(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	p := passkey(t, s, ada.ID, "laptop", 3)
	err := inTx(t, s, func(ctx context.Context, tx Store) error {
		NotFound(t, "another's passkey locked", tx.LockPasskey(ctx, p.ID, bob.ID))
		if err := tx.LockPasskey(ctx, p.ID, ada.ID); err != nil {
			return err
		}
		if err := tx.LockPasskeysOf(ctx, ada.ID); err != nil {
			return err
		}
		return tx.LockPasskeys(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	NotFound(t, "another's passkey deleted", s.DeletePasskey(ctx, p.ID, bob.ID))
	if err := s.DeletePasskey(ctx, p.ID, ada.ID); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.PasskeysOfUser(ctx, ada.ID))(t); len(got) != 0 {
		t.Errorf("left %+v", got)
	}
	NotFound(t, "a deleted passkey deleted again", s.DeletePasskey(ctx, p.ID, ada.ID))
}

func passkeySessions(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	p, other := passkey(t, s, ada.ID, "laptop", 2), passkey(t, s, ada.ID, "phone", 3)
	live, revoked := session(t, s, ada.ID, &p.ID, 4), session(t, s, ada.ID, &p.ID, 5)
	kept := session(t, s, ada.ID, &other.ID, 6)
	if err := s.RevokeSession(ctx, revoked.ID, ada.ID, At(7)); err != nil {
		t.Fatal(err)
	}
	ended := Must(s.EndPasskeySessions(ctx, p.ID, At(8)))(t)
	if len(ended) != 1 || ended[0].ID != live.ID || ended[0].UserID != ada.ID {
		t.Errorf("ended %+v, want the live %v alone", ended, live.ID)
	}
	if err := s.DeletePasskey(ctx, p.ID, ada.ID); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.SessionByID(ctx, live.ID))(t); !got.Revoked || got.Passkey != nil {
		t.Errorf("the ended session after its passkey went: %+v", got)
	}
	left := Must(s.SessionsOfUser(ctx, ada.ID, At(9), time.Time{}))(t)
	if !slices.Equal(sessionIDs(left), []uuid.UUID{kept.ID}) {
		t.Errorf("live sessions %v, want %v", sessionIDs(left), kept.ID)
	}
	if _, err := s.EndPasskeySessions(ctx, uuid.NewV7(), At(10)); err != nil && !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("an unknown passkey's sessions: %v", err)
	}
}

// session stores a session of userID that passkeyID started at minute,
// live for a day.
func session(t *testing.T, s Store, userID uuid.UUID, passkeyID *uuid.UUID, minute int) identity.Session {
	t.Helper()
	tok := Handle()
	x := identity.Session{
		ID: uuid.NewV7(), TokenHash: tok, UserID: userID, UserAgent: "Browser", CreatedAt: At(minute), LastSeenAt: At(minute),
		ExpiresAt: At(minute).Add(24 * time.Hour), Passkey: passkeyID,
	}
	if err := s.InsertSession(t.Context(), x); err != nil {
		t.Fatal(err)
	}
	return x
}

func sessionIDs(sessions []identity.Session) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(sessions))
	for _, x := range sessions {
		out = append(out, x.ID)
	}
	return out
}

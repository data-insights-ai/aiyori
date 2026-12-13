// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

func keys(t *testing.T, s Stores) {
	ctx, a := t.Context(), s.Account()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	if _, err := a.Keys(ctx, ada); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("before they are set: %v", err)
	}
	k := newKeys(ada, newPasskey("cred", at))
	setKeys(t, a, k)
	setKeys(t, a, newKeys(bob))
	got, err := a.Keys(ctx, ada)
	if err != nil || got.UserID != ada || !bytes.Equal(got.IdentityKey, k.IdentityKey) || !bytes.Equal(got.Recovery, k.Recovery) || got.Generation != 1 ||
		!got.UpdatedAt.Equal(at) || !got.RecoveryUpdatedAt.Equal(at) || got.Renewal != nil || len(got.Passkeys) != 1 || !samePasskey(got.Passkeys[0], k.Passkeys[0]) {
		t.Errorf("as set: %+v, %v", got, err)
	}
	locked(t, a, ada)
	if m, err := a.IdentityKeys(ctx, []uuid.UUID{ada, uuid.NewV7()}); err != nil || len(m) != 1 || !bytes.Equal(m[ada], k.IdentityKey) {
		t.Errorf("the identity keys: %v, %v", m, err)
	}
	keysReset(t, s, ada)
	keysErased(t, s, ada, bob)
}

func samePasskey(a, b account.Passkey) bool {
	return bytes.Equal(a.CredentialID, b.CredentialID) && bytes.Equal(a.Wrapped, b.Wrapped) && a.Name == b.Name && a.CreatedAt.Equal(b.CreatedAt)
}

// locked: LockKeys reads them in a transaction, for writing or not.
func locked(t *testing.T, a account.Store, user uuid.UUID) {
	err := a.InTx(t.Context(), func(ctx context.Context, tx account.Store) error {
		for _, write := range []bool{true, false} {
			if k, err := tx.LockKeys(ctx, user, write); err != nil || k.UserID != user || len(k.Passkeys) != 1 {
				t.Errorf("locked to write %v: %+v, %v", write, k, err)
			}
		}
		if _, err := tx.LockKeys(ctx, uuid.NewV7(), true); !errors.Is(err, encryption.ErrNotFound) {
			t.Errorf("locking none: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// keysReset: new keys drop the passkeys and the entries and revoke the
// devices the old identity key certified, keeping an earlier revocation;
// the devices lose their KeyPackages.
func keysReset(t *testing.T, s Stores, ada uuid.UUID) {
	ctx, a, d := t.Context(), s.Account(), s.Devices()
	active, revoked := newDevice(ada), newDevice(ada)
	insertDevices(t, d, active, revoked)
	revocation := testBytes(3, 64)
	if err := d.RevokeDevice(ctx, revoked.ID, at.Add(-time.Hour), revocation); err != nil {
		t.Fatal(err)
	}
	if err := d.AddKeyPackages(ctx, active.ID, [][]byte{[]byte("test kp")}, []byte("test last resort"), at); err != nil {
		t.Fatal(err)
	}
	appendEntry(t, a, newEntry(ada, 1, 1))
	reset := newKeys(ada, newPasskey("other", at))
	reset.IdentityKey, reset.UpdatedAt = testBytes(4, 32), at.Add(time.Hour)
	setKeys(t, a, reset)
	got, _ := a.Keys(ctx, ada)
	if !bytes.Equal(got.IdentityKey, reset.IdentityKey) || !got.UpdatedAt.Equal(reset.UpdatedAt) ||
		len(got.Passkeys) != 1 || string(got.Passkeys[0].CredentialID) != "other" {
		t.Errorf("after the reset: %+v", got)
	}
	if n, _ := a.CountEntries(ctx, ada, -1); n != 0 {
		t.Errorf("entries after the reset: %d", n)
	}
	list, err := d.DevicesByID(ctx, []uuid.UUID{active.ID, revoked.ID})
	if err != nil || len(list) != 2 {
		t.Fatalf("the devices: %+v, %v", list, err)
	}
	byID := map[uuid.UUID]devices.Device{list[0].ID: list[0], list[1].ID: list[1]}
	if r := byID[active.ID]; r.RevokedAt == nil || !r.RevokedAt.Equal(reset.UpdatedAt) || r.Revocation != nil {
		t.Errorf("the active device after the reset: %+v", r)
	}
	if r := byID[revoked.ID]; r.RevokedAt == nil || !r.RevokedAt.Equal(at.Add(-time.Hour)) || !bytes.Equal(r.Revocation, revocation) {
		t.Errorf("the revoked device after the reset: %+v", r)
	}
	if _, err := d.ClaimKeyPackage(ctx, active.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("a KeyPackage after the reset: %v", err)
	}
}

// keysErased: the keys and entries go, the devices are revoked and
// nameless; another person's stay.
func keysErased(t *testing.T, s Stores, ada, bob uuid.UUID) {
	ctx, a, d := t.Context(), s.Account(), s.Devices()
	fresh := newDevice(ada)
	insertDevices(t, d, fresh)
	appendEntry(t, a, newEntry(ada, 1, 2), newEntry(bob, 1, 2))
	if err := a.EraseKeys(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Keys(ctx, ada); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("erased keys: %v", err)
	}
	if n, _ := a.CountEntries(ctx, ada, -1); n != 0 {
		t.Errorf("erased entries: %d", n)
	}
	if got, err := d.Device(ctx, fresh.ID); err != nil || got.RevokedAt == nil || got.Name != "" {
		t.Errorf("an erased person's device: %+v, %v", got, err)
	}
	if _, err := a.Keys(ctx, bob); err != nil {
		t.Errorf("bob's keys: %v", err)
	}
	if n, _ := a.CountEntries(ctx, bob, -1); n != 1 {
		t.Errorf("bob's entries: %d", n)
	}
}

func renewal(t *testing.T, s Stores) {
	ctx, a := t.Context(), s.Account()
	ada := uuid.NewV7()
	if err := a.StartRenewal(ctx, ada, uuid.NewV7()); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("a renewal before the keys: %v", err)
	}
	setKeys(t, a, newKeys(ada, newPasskey("cred", at)))
	appendEntry(t, a, newEntry(ada, 1, 1), newEntry(ada, 2, 2))
	started := uuid.NewV7()
	if err := a.StartRenewal(ctx, ada, started); err != nil {
		t.Fatal(err)
	}
	if k, _ := a.Keys(ctx, ada); k.Renewal == nil || *k.Renewal != started {
		t.Errorf("the renewal started: %+v", k)
	}
	if n1, _ := a.CountEntries(ctx, ada, 1); n1 != 1 {
		t.Errorf("the current generation's entries: %d", n1)
	}
	if n2, _ := a.CountEntries(ctx, ada, 2); n2 != 0 {
		t.Errorf("the next generation's entries: %d", n2)
	}
	pk := newPasskey("renewed", at.Add(time.Hour))
	wrapped := []byte("test wrapped by the new code")
	if err := a.Rotate(ctx, ada, uuid.NewV7(), 2, wrapped, pk, at.Add(time.Hour)); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("another renewal: %v", err)
	}
	if err := a.Rotate(ctx, ada, started, 3, wrapped, pk, at.Add(time.Hour)); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("not the next generation: %v", err)
	}
	if err := a.Rotate(ctx, ada, started, 2, wrapped, pk, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	k, _ := a.Keys(ctx, ada)
	if k.Generation != 2 || k.Renewal != nil || !bytes.Equal(k.Recovery, wrapped) || !k.RecoveryUpdatedAt.Equal(at.Add(time.Hour)) || !k.UpdatedAt.Equal(at) ||
		len(k.Passkeys) != 1 || !samePasskey(k.Passkeys[0], pk) {
		t.Errorf("rotated: %+v", k)
	}
	if err := a.Rotate(ctx, ada, started, 3, wrapped, pk, at.Add(time.Hour)); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("rotated twice by one renewal: %v", err)
	}
	if err := a.StartRenewal(ctx, ada, uuid.NewV7()); err != nil {
		t.Fatal(err)
	}
	setKeys(t, a, newKeys(ada))
	if k, _ := a.Keys(ctx, ada); k.Renewal != nil || k.Generation != 1 {
		t.Errorf("new keys end the renewal: %+v", k)
	}
}

func passkeys(t *testing.T, s Stores) {
	ctx, a := t.Context(), s.Account()
	ada := uuid.NewV7()
	if err := a.AddPasskey(ctx, ada, newPasskey("a", at)); err == nil {
		t.Error("a passkey of no keys was stored")
	}
	setKeys(t, a, newKeys(ada, newPasskey("b", at)))
	again := newPasskey("b", at.Add(time.Hour))
	again.Wrapped, again.Name = []byte("test wrapped again"), "renamed"
	for _, pk := range []account.Passkey{newPasskey("a", at), newPasskey("c", at.Add(-time.Hour)), again} {
		if err := a.AddPasskey(ctx, ada, pk); err != nil {
			t.Fatal(err)
		}
	}
	k, _ := a.Keys(ctx, ada)
	if len(k.Passkeys) != 3 || string(k.Passkeys[0].CredentialID) != "c" || string(k.Passkeys[1].CredentialID) != "a" || !samePasskey(k.Passkeys[2], again) {
		t.Errorf("oldest first, then by credential, b replaced: %+v", k.Passkeys)
	}
	if err := a.RemovePasskey(ctx, ada, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := a.RemovePasskey(ctx, ada, []byte("a")); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
	if err := a.RemovePasskey(ctx, uuid.NewV7(), []byte("b")); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	if k, _ := a.Keys(ctx, ada); len(k.Passkeys) != 2 {
		t.Errorf("after the removal: %+v", k.Passkeys)
	}
}

// newEntry is an entry of user's generation with dedupe key n.
func newEntry(user uuid.UUID, generation int64, n byte) account.Entry {
	return account.Entry{
		ID: uuid.NewV7(), UserID: user, Generation: generation,
		Dedupe: testBytes(n, account.DedupeSize), Data: []byte("test entry"), CreatedAt: at,
	}
}

func appendEntry(t *testing.T, a account.Store, es ...account.Entry) {
	t.Helper()
	for _, e := range es {
		if err := a.AppendEntry(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
}

func entryID(e account.Entry) uuid.UUID { return e.ID }

func entries(t *testing.T, s Stores) {
	ctx, a := t.Context(), s.Account()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	first, second, third, next := newEntry(ada, 1, 1), newEntry(ada, 1, 2), newEntry(ada, 1, 3), newEntry(ada, 2, 1)
	appendEntry(t, a, next, third, first, second, newEntry(bob, 1, 1))
	if err := a.AppendEntry(ctx, newEntry(ada, 1, 2)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a dedupe the generation keeps: %v", err)
	}
	taken := newEntry(ada, 1, 9)
	taken.ID = first.ID
	if err := a.AppendEntry(ctx, taken); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a taken id: %v", err)
	}
	got, err := a.EntryByDedupe(ctx, ada, 1, second.Dedupe)
	if err != nil || got.ID != second.ID || got.UserID != ada || got.Generation != 1 || !bytes.Equal(got.Data, second.Data) || !got.CreatedAt.Equal(at) {
		t.Errorf("by dedupe: %+v, %v", got, err)
	}
	if _, err := a.EntryByDedupe(ctx, ada, 3, first.Dedupe); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("of another generation: %v", err)
	}
	for _, c := range []struct {
		user       uuid.UUID
		generation int64
		want       int
	}{{ada, 1, 3}, {ada, 2, 1}, {ada, -1, 4}, {bob, -1, 1}} {
		if n, err := a.CountEntries(ctx, c.user, c.generation); err != nil || n != c.want {
			t.Errorf("count of generation %d: %d, %v", c.generation, n, err)
		}
	}
	page, err := a.Entries(ctx, ada, uuid.UUID{}, 2)
	if err != nil || !slices.Equal(ids(page, entryID), []uuid.UUID{first.ID, second.ID}) {
		t.Errorf("the first page, by id: %+v, %v", page, err)
	}
	if page, _ := a.Entries(ctx, ada, second.ID, 10); !slices.Equal(ids(page, entryID), []uuid.UUID{third.ID, next.ID}) {
		t.Errorf("after the second: %+v", page)
	}
	if n, err := a.PruneEntries(ctx, ada, 2); err != nil || n != 3 {
		t.Errorf("pruned: %d, %v", n, err)
	}
	if n, _ := a.CountEntries(ctx, bob, -1); n != 1 {
		t.Errorf("bob's after ada's pruning: %d", n)
	}
}

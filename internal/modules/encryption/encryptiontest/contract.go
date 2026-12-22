// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// Stores are the parts' stores on one state, as the fake and the
// postgres store both give them: a reset of keys revokes devices, a
// group seats them.
type Stores interface {
	Account() account.Store
	Devices() devices.Store
	Groups() mlsgroups.Store
}

// StoreContract is what every account.Store, devices.Store and
// mlsgroups.Store holds: this package's fake in its unit test and the
// postgres store in its integration test, so the fake cannot drift from
// the real store. open returns empty stores. The keys, signatures and
// MLS messages are test bytes of the sizes the schema keeps.
func StoreContract(t *testing.T, open func(t *testing.T) Stores) {
	t.Run("keys: set, read, reset with the devices revoked, erased", func(t *testing.T) { keys(t, open(t)) })
	t.Run("keys: a renewal rotates the backup key to the next generation", func(t *testing.T) { renewal(t, open(t)) })
	t.Run("keys: passkeys kept by credential, oldest first", func(t *testing.T) { passkeys(t, open(t)) })
	t.Run("keys: entries once per dedupe, paged by id, counted, pruned", func(t *testing.T) { entries(t, open(t)) })
	t.Run("devices: stored once, listed by id, revoked once", func(t *testing.T) { storedDevices(t, open(t)) })
	t.Run("devices: KeyPackages handed out oldest first, then the last resort", func(t *testing.T) { keyPackages(t, open(t)) })
	t.Run("groups: inserted once, set, seated by device", func(t *testing.T) { seatedGroups(t, open(t)) })
	t.Run("groups: commits by generation and epoch, rolled back, expired", func(t *testing.T) { commits(t, open(t)) })
	t.Run("groups: pages of commits by bytes, changes whole", func(t *testing.T) { commitPages(t, open(t)) })
	t.Run("groups: welcomes by device, gone with a revocation or a rollback", func(t *testing.T) { welcomes(t, open(t)) })
	t.Run("groups: skips and reports of a commit", func(t *testing.T) { skipsAndReports(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

// at is a time the database keeps exactly: microseconds, UTC.
var at = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// testBytes are n bytes of b: no key, only of a key's size.
func testBytes(b byte, n int) []byte { return bytes.Repeat([]byte{b}, n) }

func newKeys(user uuid.UUID, passkeys ...account.Passkey) account.Keys {
	return account.Keys{
		UserID: user, IdentityKey: testBytes(1, 32), Recovery: []byte("test wrapped by the code"), Passkeys: passkeys, Generation: 1,
		UpdatedAt: at, RecoveryUpdatedAt: at,
	}
}

func newPasskey(credential string, created time.Time) account.Passkey {
	return account.Passkey{CredentialID: []byte(credential), Wrapped: []byte("test wrapped by " + credential), Name: credential, CreatedAt: created}
}

func setKeys(t *testing.T, s account.Store, k account.Keys) {
	t.Helper()
	if err := s.SetKeys(t.Context(), k); err != nil {
		t.Fatal(err)
	}
}

// newDevice is a device of user with a signature key of its own.
func newDevice(user uuid.UUID) devices.Device {
	id := uuid.NewV7()
	return devices.Device{ID: id, UserID: user, Name: "Browser", SignatureKey: append(id[:], id[:]...), Certificate: testBytes(2, 64), CreatedAt: at}
}

func insertDevices(t *testing.T, s devices.Store, ds ...devices.Device) {
	t.Helper()
	for _, d := range ds {
		if err := s.InsertDevice(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
}

func deviceID(d devices.Device) uuid.UUID { return d.ID }

func ids[T any](list []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, v := range list {
		out[i] = id(v)
	}
	return out
}

func transactions(t *testing.T, s Stores) {
	ctx := t.Context()
	event := encryption.Event{Type: encryption.KeysChanged, UserID: uuid.NewV7()}
	for name, emit := range map[string]func(context.Context, encryption.Event) error{
		"account": s.Account().Emit, "devices": s.Devices().Emit, "groups": s.Groups().Emit,
	} {
		if err := emit(ctx, event); err == nil {
			t.Errorf("%s: an event outside a transaction was taken; it would go out with no change", name)
		}
	}
	boom := errors.New("boom")
	k := newKeys(event.UserID)
	err := s.Account().InTx(ctx, func(ctx context.Context, tx account.Store) error {
		if err := tx.SetKeys(ctx, k); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Account().Keys(ctx, k.UserID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("the failed transaction's keys: %v", err)
	}
	d := newDevice(k.UserID)
	err = s.Devices().InTx(ctx, func(ctx context.Context, tx devices.Store) error {
		if err := tx.InsertDevice(ctx, d); err != nil {
			return err
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.DevicesChanged, UserID: d.UserID})
	})
	if _, getErr := s.Devices().Device(ctx, d.ID); err != nil || getErr != nil {
		t.Errorf("a transaction that succeeds: %v, %v", err, getErr)
	}
	g := newGroup(uuid.NewV7())
	err = s.Groups().InTx(ctx, func(ctx context.Context, tx mlsgroups.Store) error {
		if err := tx.InsertGroup(ctx, g); err != nil {
			return err
		}
		if err := tx.Emit(ctx, encryption.Event{Type: encryption.GroupCommitted, ChannelID: g.ChannelID}); err != nil {
			return err
		}
		return boom
	})
	if _, getErr := s.Groups().Group(ctx, g.ChannelID); !errors.Is(err, boom) || !errors.Is(getErr, encryption.ErrNotFound) {
		t.Errorf("the failed transaction's group: %v, %v", err, getErr)
	}
}

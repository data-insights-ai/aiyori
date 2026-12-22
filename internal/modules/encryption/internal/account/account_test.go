// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package account_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
)

var passkey = account.Passkey{CredentialID: []byte("cred"), Wrapped: []byte("wrapped")}

// Setting up keys and renewing the recovery code restore access: only in
// a browser session, never with an API key; both are audited.
func TestKeysAreSetInABrowserSessionOnly(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ctx, id := h.Person()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key := h.Key(id, identity.ScopeEncryptionWrite)
	if _, err := h.Account.SetUp(key, pub, []byte("r"), passkey, true); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("with an API key: %v", err)
	}
	if _, err := h.Account.SetUp(ctx, pub[:5], []byte("r"), passkey, true); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a short key: %v", err)
	}
	if _, err := h.Account.SetUp(ctx, pub, nil, passkey, true); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("without a recovery code: %v", err)
	}
	if _, err := h.Account.SetUp(ctx, pub, []byte("r"), passkey, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Account.StartRenewal(key); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("starting a renewal with an API key: %v", err)
	}
	renewal, next, err := h.Account.StartRenewal(ctx)
	if err != nil || next != 2 {
		t.Fatalf("start: %d, %v", next, err)
	}
	if err := h.Account.Rotate(key, renewal, 2, []byte("new"), passkey); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("renewing with an API key: %v", err)
	}
	if err := h.Account.Rotate(ctx, renewal, 2, []byte("new"), passkey); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if k, err := h.Account.Keys(key); err != nil || string(k.Recovery) != "new" || k.Generation != 2 {
		t.Errorf("keys: %+v, %v", k, err)
	}
	if err := h.Account.Recovered(key, "recoveryCode"); err != nil {
		t.Error(err)
	}
	want := []audit.Action{audit.EncryptionKeysSet, audit.EncryptionRecoveryRenewed, audit.EncryptionBackupRecovered}
	if got := h.Audit.Actions(); !slices.Equal(got, want) {
		t.Errorf("audit %v, want %v", got, want)
	}
}

// Setting up again resets: the old backup and every device go.
func TestAResetDropsTheBackupAndTheDevices(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	h.Device(ada)
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("entry"), dedupe("entry"), 1, nil); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := h.Account.SetUp(ada.Ctx, pub, []byte("r"), passkey, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Devices.Mine(ada.Ctx); len(list) != 0 {
		t.Errorf("devices after a reset: %+v", list)
	}
	if list, _ := h.Account.Entries(ada.Ctx, uuid.UUID{}, 0); len(list) != 0 {
		t.Errorf("entries after a reset: %+v", list)
	}
}

// A page that took the person for new, as it could not read their keys,
// replaces nothing.
func TestAFirstSetUpNeverResets(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	h.Device(ada)
	before, err := h.Account.Keys(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, err = h.Account.SetUp(ada.Ctx, pub, []byte("r"), passkey, true)
	if !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a first set-up over keys: %v, want a conflict", err)
	}
	after, err := h.Account.Keys(ada.Ctx)
	if err != nil || !slices.Equal(after.IdentityKey, before.IdentityKey) {
		t.Errorf("the identity key changed: %v", err)
	}
	list, err := h.Devices.Mine(ada.Ctx)
	if err != nil || len(list) != 1 {
		t.Errorf("devices: %+v, %v", list, err)
	}
}

// The backup's entries are the person's own and come in order.
func TestBackupEntriesAreThePersonsOwn(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ctx, _ := h.Person()
	if _, err := h.Account.AppendEntry(ctx, []byte("x"), dedupe("x"), 1, nil); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("before setting up: %v", err)
	}
	ada, bob := h.SetUp(), h.SetUp()
	first, _ := h.Account.AppendEntry(ada.Ctx, []byte("one"), dedupe("one"), 1, nil)
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("two"), dedupe("two"), 1, nil); err != nil {
		t.Fatal(err)
	}
	// A second device storing the same entry finds it kept.
	if again, err := h.Account.AppendEntry(ada.Ctx, []byte("one, encrypted anew"), dedupe("one"), 1, nil); err != nil || again.ID != first.ID {
		t.Errorf("the same entry again: %+v, %v", again, err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("x"), []byte("short"), 1, nil); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a short dedupe key: %v", err)
	}
	if list, _ := h.Account.Entries(ada.Ctx, first.ID, 0); len(list) != 1 || string(list[0].Data) != "two" {
		t.Errorf("after the first: %+v", list)
	}
	if list, _ := h.Account.Entries(bob.Ctx, uuid.UUID{}, 0); len(list) != 0 {
		t.Errorf("bob reads ada's: %+v", list)
	}
	if err := h.Account.AddPasskey(ada.Ctx, account.Passkey{CredentialID: []byte("two"), Wrapped: []byte("w")}); err != nil {
		t.Fatal(err)
	}
	if k, _ := h.Account.Keys(ada.Ctx); len(k.Passkeys) != 2 {
		t.Errorf("passkeys: %+v", k.Passkeys)
	}
}

// dedupe is an entry's dedupe key, as the browser's keyed hash would be.
func dedupe(of string) []byte {
	sum := sha256.Sum256([]byte(of))
	return sum[:]
}

// Renewing the code makes a new backup key: entries of the old one are
// refused, stored again under the new one, and the old pruned; a removed
// passkey goes, but never the last one; each is audited.
func TestRotatingRetiresTheOldBackupKey(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("old"), dedupe("m1"), 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Account.AddPasskey(ada.Ctx, account.Passkey{CredentialID: []byte("lost"), Wrapped: []byte("w")}); err != nil {
		t.Fatal(err)
	}
	key := h.Key(ada.ID, identity.ScopeEncryptionWrite)
	if err := h.Account.RemovePasskey(key, []byte("lost")); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("removing with an API key: %v", err)
	}
	if err := h.Account.RemovePasskey(ada.Ctx, []byte("lost")); err != nil {
		t.Fatal(err)
	}
	if err := h.Account.RemovePasskey(ada.Ctx, []byte("cred")); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("removing the last passkey: %v", err)
	}
	// A renewal stores the entries under the next generation first, then
	// switches to it; a generation past the next is refused.
	renewal, _, err := h.Account.StartRenewal(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("old, again"), dedupe("m1"), 2, &renewal); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("ahead"), dedupe("m1"), 3, &renewal); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("an entry two generations ahead: %v", err)
	}
	if err := h.Account.Rotate(ada.Ctx, renewal, 3, []byte("new code"), passkey); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("rotating past the next generation: %v", err)
	}
	if err := h.Account.Rotate(ada.Ctx, renewal, 2, []byte("new code"), passkey); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if err := h.Account.Rotate(ada.Ctx, renewal, 2, []byte("other code"), passkey); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a second device rotating to the same generation: %v", err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("late"), dedupe("m2"), 1, nil); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("an entry of the old key: %v", err)
	}
	if _, err := h.Account.PruneEntries(ada.Ctx, 3); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("pruning the current generation: %v", err)
	}
	if n, err := h.Account.PruneEntries(ada.Ctx, 2); err != nil || n != 1 {
		t.Errorf("pruned %d, %v", n, err)
	}
	if list, _ := h.Account.Entries(ada.Ctx, uuid.UUID{}, 0); len(list) != 1 || list[0].Generation != 2 {
		t.Errorf("entries: %+v", list)
	}
	want := []audit.Action{audit.EncryptionKeysSet, audit.EncryptionPasskeyAdded, audit.EncryptionPasskeyRemoved, audit.EncryptionRecoveryRenewed}
	if got := h.Audit.Actions(); !slices.Equal(got, want) {
		t.Errorf("audit %v, want %v", got, want)
	}
}

// A full backup says so (507), not as a conflict.
func TestAFullBackupSaysSo(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	h.Store.FillEntries(ada.ID, 1, account.MaxEntries-1)
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("e"), dedupe("last"), 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("e"), dedupe("one more"), 1, nil); !errors.Is(err, encryption.ErrFull) {
		t.Errorf("one more: %v", err)
	}
}

// Only the renewal a browser session started writes the next generation:
// an API key, no renewal or an earlier one are refused; starting a renewal
// drops what the next generation held, and ends the one before.
func TestOnlyTheRenewalStartedWritesTheNextGeneration(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	key := h.Key(ada.ID, identity.ScopeEncryptionWrite)
	first, _, err := h.Account.StartRenewal(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Account.AppendEntry(key, []byte("p"), dedupe("p"), 2, &first); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("an API key writing the next generation: %v", err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("p"), dedupe("p"), 2, nil); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("no renewal: %v", err)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("left"), dedupe("left"), 2, &first); err != nil {
		t.Fatal(err)
	}
	second, _, err := h.Account.StartRenewal(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Account.Entries(ada.Ctx, uuid.UUID{}, 0); len(list) != 0 {
		t.Errorf("what the broken renewal left: %+v", list)
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("p"), dedupe("p"), 2, &first); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("the earlier renewal: %v", err)
	}
	if err := h.Account.Rotate(ada.Ctx, first, 2, []byte("code"), passkey); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("rotating by the earlier renewal: %v", err)
	}
	if err := h.Account.Rotate(ada.Ctx, second, 2, []byte("code"), passkey); err != nil {
		t.Fatal(err)
	}
}

// Pending entries count toward their own generation only: a renewal of a
// nearly full backup leaves the current generation writable.
func TestPendingEntriesCountTowardNoOtherGeneration(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	h.Store.FillEntries(ada.ID, 1, account.MaxEntries-1)
	renewal, _, err := h.Account.StartRenewal(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := h.Account.AppendEntry(ada.Ctx, []byte("p"), dedupe(fmt.Sprint("p", i)), 2, &renewal); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Account.AppendEntry(ada.Ctx, []byte("e"), dedupe("last"), 1, nil); err != nil {
		t.Errorf("the current generation's last entry: %v", err)
	}
}

// A passkey keeps the name the person gave it, at most 100 characters,
// also when renewing the code keeps it as the one that opens the backup.
func TestAPasskeyKeepsItsName(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	long := account.Passkey{CredentialID: []byte("long"), Wrapped: []byte("w"), Name: strings.Repeat("x", 101)}
	if err := h.Account.AddPasskey(ada.Ctx, long); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a name too long: %v", err)
	}
	phone := account.Passkey{CredentialID: []byte("phone"), Wrapped: []byte("w"), Name: "Phone"}
	if err := h.Account.AddPasskey(ada.Ctx, phone); err != nil {
		t.Fatal(err)
	}
	renewal, next, err := h.Account.StartRenewal(ada.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Account.Rotate(ada.Ctx, renewal, next, []byte("code"), account.Passkey{CredentialID: []byte("phone"), Wrapped: []byte("w2")}); err != nil {
		t.Fatal(err)
	}
	k, err := h.Account.Keys(ada.Ctx)
	if err != nil || len(k.Passkeys) != 1 || k.Passkeys[0].Name != "Phone" {
		t.Errorf("after renewing: %+v, %v", k.Passkeys, err)
	}
}

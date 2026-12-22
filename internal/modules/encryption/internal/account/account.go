// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package account is a person's own keys on the server: the public half
// of their identity key, which certifies their devices, and their key
// backup. The backup key is made in the browser and reaches the server
// only wrapped, once by a key derived from a passkey's WebAuthn PRF output
// and once by a key derived from the recovery code; the backup's entries
// are encrypted with it. Nobody else, an admin neither, can open it
// (docs/adr/0006-end-to-end-encryption.md, "Recovery and history").
package account

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// Limits of what a person keeps.
const (
	// IdentityKeySize is an Ed25519 public key's.
	IdentityKeySize = 32
	// MaxWrapped bounds a wrapped backup key (salt, nonce, key and tag).
	MaxWrapped = 512
	// MaxCredentialID bounds a passkey's credential id (WebAuthn: 1023).
	MaxCredentialID = 1023
	// MaxPasskeys is how many passkeys may open one backup.
	MaxPasskeys = 10
	// MaxPasskeyName bounds a passkey's name, in characters.
	MaxPasskeyName = 100
	// MaxEntry bounds one encrypted entry of the backup.
	MaxEntry = 256 << 10
	// MaxEntries is how many entries one generation of a backup keeps.
	MaxEntries = 20000
	// DedupeSize is the size of an entry's dedupe key (HMAC-SHA-256).
	DedupeSize = 32
)

// Keys are a person's identity key and their wrapped backup key.
type Keys struct {
	UserID      uuid.UUID
	IdentityKey []byte
	// Recovery is the backup key wrapped by the recovery code.
	Recovery []byte
	Passkeys []Passkey
	// Generation counts the backup keys: a new one comes with each
	// renewed recovery code (Rotate).
	Generation        int64
	UpdatedAt         time.Time
	RecoveryUpdatedAt time.Time
	// Renewal is the renewal of the backup key a browser session started
	// (StartRenewal), nil when none runs.
	Renewal *uuid.UUID
}

// Passkey is the backup key wrapped by a key derived from a passkey's PRF
// output; the credential id lets the browser ask for that passkey.
type Passkey struct {
	CredentialID []byte
	Wrapped      []byte
	// Name is what the person calls it (the browser or device it is on,
	// unless they named it), so they tell their passkeys apart.
	Name      string
	CreatedAt time.Time
}

// Entry is one encrypted piece of a person's backup: what their devices
// decrypted, so a new device reads the history (owner's decision 2).
type Entry struct {
	ID     uuid.UUID
	UserID uuid.UUID
	// Generation is the backup key's it is encrypted with.
	Generation int64
	// Dedupe is the browser's keyed hash of what it holds: the same one
	// is kept once per generation.
	Dedupe    []byte
	Data      []byte
	CreatedAt time.Time
}

// Store keeps the keys and entries.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	encryption.Emitter

	Keys(ctx context.Context, userID uuid.UUID) (Keys, error)
	// LockKeys reads the keys and locks them until the transaction ends:
	// for a change of the renewal or generation when write, else so that
	// none happens meanwhile.
	LockKeys(ctx context.Context, userID uuid.UUID, write bool) (Keys, error)
	IdentityKeys(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID][]byte, error)
	// SetKeys stores a person's first keys, or replaces them: then their
	// passkeys and entries go and their devices are revoked, as nothing
	// the old identity key certified holds.
	SetKeys(ctx context.Context, k Keys) error
	// Rotate replaces the backup key's wraps with ones of a new backup
	// key: the recovery code's and one passkey's; it answers the new
	// generation.
	Rotate(ctx context.Context, userID, renewal uuid.UUID, generation int64, recovery []byte, pk Passkey, at time.Time) error
	// StartRenewal records the renewal started and deletes the entries of
	// the next generation; ErrNotFound before keys are set up.
	StartRenewal(ctx context.Context, userID, renewal uuid.UUID) error
	AddPasskey(ctx context.Context, userID uuid.UUID, pk Passkey) error
	// RemovePasskey is ErrNotFound for a passkey the backup does not have.
	RemovePasskey(ctx context.Context, userID uuid.UUID, credentialID []byte) error
	AppendEntry(ctx context.Context, e Entry) error
	// EntryByDedupe is ErrNotFound when the generation keeps none so.
	EntryByDedupe(ctx context.Context, userID uuid.UUID, generation int64, dedupe []byte) (Entry, error)
	// CountEntries counts one generation's entries; a negative generation
	// counts all.
	CountEntries(ctx context.Context, userID uuid.UUID, generation int64) (int, error)
	Entries(ctx context.Context, userID, after uuid.UUID, limit int) ([]Entry, error)
	// PruneEntries deletes the entries of generations before one.
	PruneEntries(ctx context.Context, userID uuid.UUID, before int64) (int, error)
	EraseKeys(ctx context.Context, userID uuid.UUID) error
}

// Service is the account part.
type Service struct {
	store Store
	audit encryption.Audit
	now   func() time.Time
}

// New returns the part on its store.
func New(store Store, a encryption.Audit, now func() time.Time) *Service {
	return &Service{store: store, audit: a, now: now}
}

// inSession is the caller when they act in a browser session: setting up
// keys and renewing the recovery code restore access, which an API key
// never does (ADR 0009).
func inSession(ctx context.Context) (identity.Principal, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if p.ViaKey() {
		return identity.Principal{}, fmt.Errorf("%w: only in a browser session", encryption.ErrForbidden)
	}
	return p, nil
}

func target(userID uuid.UUID) string { return "users/" + userID.String() }

// SetUp stores the caller's identity key and backup key, wrapped by their
// recovery code and their first passkey. Doing it again resets them: the
// old backup and every device go (a person who lost both ways in). With
// firstOnly it is refused (ErrConflict) for a person who has keys: a page
// that took them for new, as it could not read their keys, resets nothing.
func (s *Service) SetUp(ctx context.Context, identityKey, recovery []byte, pk Passkey, firstOnly bool) (Keys, error) {
	p, err := inSession(ctx)
	if err != nil {
		return Keys{}, err
	}
	if len(identityKey) != IdentityKeySize {
		return Keys{}, fmt.Errorf("%w: identityKey: an Ed25519 public key of %d bytes", encryption.ErrInvalidInput, IdentityKeySize)
	}
	if err := checkWraps(recovery, pk); err != nil {
		return Keys{}, err
	}
	now := s.now()
	pk.CreatedAt = now
	k := Keys{UserID: p.UserID, IdentityKey: identityKey, Recovery: recovery, Passkeys: []Passkey{pk}, Generation: 1, UpdatedAt: now, RecoveryUpdatedAt: now}
	reset := false
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		_, err := tx.Keys(ctx, p.UserID)
		switch {
		case err == nil && firstOnly:
			return fmt.Errorf("%w: reset: the person has keys", encryption.ErrConflict)
		case err == nil:
			reset = true
		case !errors.Is(err, encryption.ErrNotFound):
			return err
		}
		if err := tx.SetKeys(ctx, k); err != nil {
			return err
		}
		if reset {
			if err := tx.Emit(ctx, encryption.Event{Type: encryption.DevicesChanged, UserID: p.UserID}); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.KeysChanged, UserID: p.UserID})
	})
	if err != nil {
		return Keys{}, err
	}
	encryption.Record(ctx, s.audit, p, audit.EncryptionKeysSet, target(p.UserID), map[string]string{"reset": fmt.Sprint(reset)})
	return k, nil
}

func checkWraps(recovery []byte, pk Passkey) error {
	return errors.Join(
		encryption.Bytes("recovery", recovery, MaxWrapped),
		checkPasskey(pk),
	)
}

// nameOf is the name of the passkey with credentialID, "" for none.
func nameOf(passkeys []Passkey, credentialID []byte) string {
	for _, p := range passkeys {
		if bytes.Equal(p.CredentialID, credentialID) {
			return p.Name
		}
	}
	return ""
}

// checkPasskey checks a passkey's wrap and name.
func checkPasskey(pk Passkey) error {
	var long error
	if utf8.RuneCountInString(pk.Name) > MaxPasskeyName {
		long = fmt.Errorf("%w: passkey.name: at most %d characters", encryption.ErrInvalidInput, MaxPasskeyName)
	}
	return errors.Join(
		encryption.Bytes("passkey.credentialId", pk.CredentialID, MaxCredentialID),
		encryption.Bytes("passkey.wrapped", pk.Wrapped, MaxWrapped),
		long,
	)
}

// Keys are the caller's own keys; ErrNotFound before they set them up.
func (s *Service) Keys(ctx context.Context) (Keys, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return Keys{}, err
	}
	return s.store.Keys(ctx, p.UserID)
}

// IdentityKeys are the public identity keys of people, for checking their
// devices' certificates; a person without keys is left out. It checks no
// caller: public keys are no secret.
func (s *Service) IdentityKeys(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID][]byte, error) {
	return s.store.IdentityKeys(ctx, userIDs)
}

// StartRenewal starts renewing the backup key, in a browser session
// only: it answers the renewal and the generation the new key is of, and
// drops what that generation held. Only this renewal then stores entries
// under it (AppendEntry) and switches to it (Rotate); starting another
// ends this one.
func (s *Service) StartRenewal(ctx context.Context) (uuid.UUID, int64, error) {
	p, err := inSession(ctx)
	if err != nil {
		return uuid.UUID{}, 0, err
	}
	renewal := uuid.NewV7()
	var generation int64
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.LockKeys(ctx, p.UserID, true)
		if err != nil {
			return err
		}
		generation = k.Generation + 1
		return tx.StartRenewal(ctx, p.UserID, renewal)
	})
	return renewal, generation, err
}

// Rotate switches to a new backup key of generation, the one after the
// current, by the renewal started (ErrConflict otherwise: another device
// renewed it, or started a renewal since), as the browser hands its wraps
// over: one by a new recovery code and one by the passkey the person
// confirmed with now. The browser stored the entries under generation
// before (AppendEntry); every other passkey and the old code open nothing
// any more, and the browser then prunes the old entries (PruneEntries).
func (s *Service) Rotate(ctx context.Context, renewal uuid.UUID, generation int64, recovery []byte, pk Passkey) error {
	p, err := inSession(ctx)
	if err != nil {
		return err
	}
	if err := checkWraps(recovery, pk); err != nil {
		return err
	}
	now := s.now()
	pk.CreatedAt = now
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.LockKeys(ctx, p.UserID, true)
		if err != nil {
			return err
		}
		// The confirmed passkey keeps its name; the page sends none.
		if pk.Name == "" {
			pk.Name = nameOf(k.Passkeys, pk.CredentialID)
		}
		if err := tx.Rotate(ctx, p.UserID, renewal, generation, recovery, pk, now); errors.Is(err, encryption.ErrNotFound) {
			return fmt.Errorf("%w: generation: another device renewed the backup key", encryption.ErrConflict)
		} else if err != nil {
			return err
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.KeysChanged, UserID: p.UserID})
	})
	if err == nil {
		encryption.Record(ctx, s.audit, p, audit.EncryptionRecoveryRenewed, target(p.UserID), map[string]string{"generation": fmt.Sprint(generation)})
	}
	return err
}

// RemovePasskey takes a passkey's wrap away, but never the last one; the
// browser then rotates the backup key (Rotate), so the passkey opens
// nothing it may have opened before.
func (s *Service) RemovePasskey(ctx context.Context, credentialID []byte) error {
	p, err := inSession(ctx)
	if err != nil {
		return err
	}
	if err := encryption.Bytes("credentialId", credentialID, MaxCredentialID); err != nil {
		return err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.Keys(ctx, p.UserID)
		if err != nil {
			return err
		}
		if len(k.Passkeys) <= 1 {
			return fmt.Errorf("%w: the backup keeps at least one passkey", encryption.ErrConflict)
		}
		if err := tx.RemovePasskey(ctx, p.UserID, credentialID); err != nil {
			return err
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.KeysChanged, UserID: p.UserID})
	})
	if err == nil {
		encryption.Record(ctx, s.audit, p, audit.EncryptionPasskeyRemoved, target(p.UserID), nil)
	}
	return err
}

// AddPasskey lets one more passkey open the caller's backup.
func (s *Service) AddPasskey(ctx context.Context, pk Passkey) error {
	p, err := inSession(ctx)
	if err != nil {
		return err
	}
	if err := checkPasskey(pk); err != nil {
		return err
	}
	pk.CreatedAt = s.now()
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		k, err := tx.Keys(ctx, p.UserID)
		if err != nil {
			return err
		}
		if len(k.Passkeys) >= MaxPasskeys {
			return fmt.Errorf("%w: at most %d passkeys open a backup", encryption.ErrConflict, MaxPasskeys)
		}
		if err := tx.AddPasskey(ctx, p.UserID, pk); err != nil {
			return err
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.KeysChanged, UserID: p.UserID})
	})
	if err == nil {
		encryption.Record(ctx, s.audit, p, audit.EncryptionPasskeyAdded, target(p.UserID), nil)
	}
	return err
}

// Recovered records that a device of the caller opened their backup, by
// passkey or by recovery code; the server learns it from no one else.
func (s *Service) Recovered(ctx context.Context, method string) error {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return err
	}
	if method != "passkey" && method != "recoveryCode" {
		return fmt.Errorf("%w: method: passkey or recoveryCode", encryption.ErrInvalidInput)
	}
	if _, err := s.store.Keys(ctx, p.UserID); err != nil {
		return err
	}
	encryption.Record(ctx, s.audit, p, audit.EncryptionBackupRecovered, target(p.UserID), map[string]string{"method": method})
	return nil
}

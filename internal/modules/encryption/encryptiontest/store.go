// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package encryptiontest has an in-memory fake of the encryption
// module's stores and Harness, the module on the real chat service, for
// its tests.
package encryptiontest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

type data struct {
	keys     map[uuid.UUID]account.Keys
	entries  []account.Entry
	devices  map[uuid.UUID]devices.Device
	packages map[uuid.UUID][][]byte
	// lastResort is each device's last-resort KeyPackage.
	lastResort map[uuid.UUID][]byte
	groups     map[uuid.UUID]mlsgroups.Group
	seats      map[uuid.UUID][]uuid.UUID
	commits    []mlsgroups.Commit
	welcomes   []mlsgroups.Welcome
	skips      []mlsgroups.Skip
	reports    []mlsgroups.Report
	events     []encryption.Event
}

func (d data) clone() data {
	keys := maps.Clone(d.keys)
	for id, k := range keys {
		k.Passkeys = slices.Clone(k.Passkeys)
		keys[id] = k
	}
	seats := maps.Clone(d.seats)
	for id, s := range seats {
		seats[id] = slices.Clone(s)
	}
	packages := maps.Clone(d.packages)
	for id, p := range packages {
		packages[id] = slices.Clone(p)
	}
	return data{
		keys: keys, entries: slices.Clone(d.entries), devices: maps.Clone(d.devices), packages: packages, lastResort: maps.Clone(d.lastResort),
		groups: maps.Clone(d.groups), seats: seats, commits: slices.Clone(d.commits), welcomes: slices.Clone(d.welcomes),
		skips: slices.Clone(d.skips), reports: slices.Clone(d.reports),
		events: slices.Clone(d.events),
	}
}

// Store is the module's state in memory; Account, Devices and Groups are
// its parts' stores on it. Events count only when their transaction
// commits.
type Store struct{ m *moduletest.Memory[data] }

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{
		keys: map[uuid.UUID]account.Keys{}, devices: map[uuid.UUID]devices.Device{}, packages: map[uuid.UUID][][]byte{}, lastResort: map[uuid.UUID][]byte{},
		groups: map[uuid.UUID]mlsgroups.Group{}, seats: map[uuid.UUID][]uuid.UUID{},
	}, data.clone)}
}

func (s *Store) lock() func() { return s.m.Lock() }
func (s *Store) data() *data  { return s.m.Data() }

// Events are the committed events.
func (s *Store) Events() []encryption.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// Emit implements encryption.Emitter: in a transaction only.
func (s *Store) Emit(_ context.Context, e encryption.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, e)
	return nil
}

// errNoRow is the fake's answer to a row whose foreign key names none,
// which the database refuses.
var errNoRow = errors.New("encryptiontest: the row it belongs to does not exist")

// Account is the account part's store.
func (s *Store) Account() account.Store { return accountStore{s} }

// Devices is the devices part's store.
func (s *Store) Devices() devices.Store { return deviceStore{s} }

// Groups is the groups part's store.
func (s *Store) Groups() mlsgroups.Store { return groupStore{s} }

// tx runs fn on a copy of the state.
func (s *Store) tx(fn func(*Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(&Store{m: m}) })
}

// revoke marks a device revoked and drops its KeyPackages and welcomes.
func (s *Store) revoke(id uuid.UUID, at time.Time) {
	d := s.data()
	dev, ok := d.devices[id]
	if !ok || dev.RevokedAt != nil {
		return
	}
	dev.RevokedAt = &at
	d.devices[id] = dev
	delete(d.packages, id)
	delete(d.lastResort, id)
	d.welcomes = slices.DeleteFunc(d.welcomes, func(w mlsgroups.Welcome) bool { return w.DeviceID == id })
}

type accountStore struct{ *Store }

func (a accountStore) InTx(ctx context.Context, fn func(context.Context, account.Store) error) error {
	return a.tx(func(s *Store) error { return fn(ctx, accountStore{s}) })
}

// LockKeys implements account.Store; the store's one lock serializes all.
func (a accountStore) LockKeys(ctx context.Context, userID uuid.UUID, _ bool) (account.Keys, error) {
	return a.Keys(ctx, userID)
}

// Keys implements account.Store: the passkeys oldest first, as the query
// orders them.
func (a accountStore) Keys(_ context.Context, userID uuid.UUID) (account.Keys, error) {
	defer a.lock()()
	k, ok := a.data().keys[userID]
	if !ok {
		return account.Keys{}, encryption.ErrNotFound
	}
	k.Passkeys = slices.SortedStableFunc(slices.Values(k.Passkeys), func(a, b account.Passkey) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), bytes.Compare(a.CredentialID, b.CredentialID))
	})
	return k, nil
}

func (a accountStore) IdentityKeys(_ context.Context, userIDs []uuid.UUID) (map[uuid.UUID][]byte, error) {
	defer a.lock()()
	out := map[uuid.UUID][]byte{}
	for _, id := range userIDs {
		if k, ok := a.data().keys[id]; ok {
			out[id] = k.IdentityKey
		}
	}
	return out, nil
}

func (a accountStore) SetKeys(_ context.Context, k account.Keys) error {
	defer a.lock()()
	d := a.data()
	if _, reset := d.keys[k.UserID]; reset {
		d.entries = slices.DeleteFunc(d.entries, func(e account.Entry) bool { return e.UserID == k.UserID })
		for id, dev := range d.devices {
			if dev.UserID == k.UserID {
				a.revoke(id, k.UpdatedAt)
			}
		}
	}
	k.Renewal = nil
	d.keys[k.UserID] = k
	return nil
}

func (a accountStore) StartRenewal(_ context.Context, userID, renewal uuid.UUID) error {
	defer a.lock()()
	d := a.data()
	k, ok := d.keys[userID]
	if !ok {
		return encryption.ErrNotFound
	}
	k.Renewal = &renewal
	d.keys[userID] = k
	d.entries = slices.DeleteFunc(d.entries, func(e account.Entry) bool {
		return e.UserID == userID && e.Generation == k.Generation+1
	})
	return nil
}

func (a accountStore) Rotate(_ context.Context, userID, renewal uuid.UUID, generation int64, wrapped []byte, pk account.Passkey, at time.Time) error {
	defer a.lock()()
	k, ok := a.data().keys[userID]
	if !ok || k.Generation+1 != generation || k.Renewal == nil || *k.Renewal != renewal {
		return encryption.ErrNotFound
	}
	k.Recovery, k.RecoveryUpdatedAt, k.Passkeys = wrapped, at, []account.Passkey{pk}
	k.Generation, k.Renewal = generation, nil
	a.data().keys[userID] = k
	return nil
}

func (a accountStore) RemovePasskey(_ context.Context, userID uuid.UUID, credentialID []byte) error {
	defer a.lock()()
	k := a.data().keys[userID]
	n := len(k.Passkeys)
	k.Passkeys = slices.DeleteFunc(k.Passkeys, func(o account.Passkey) bool { return slices.Equal(o.CredentialID, credentialID) })
	if len(k.Passkeys) == n {
		return encryption.ErrNotFound
	}
	a.data().keys[userID] = k
	return nil
}

func (a accountStore) EntryByDedupe(_ context.Context, userID uuid.UUID, generation int64, dedupe []byte) (account.Entry, error) {
	defer a.lock()()
	for _, e := range a.data().entries {
		if e.UserID == userID && e.Generation == generation && slices.Equal(e.Dedupe, dedupe) {
			return e, nil
		}
	}
	return account.Entry{}, encryption.ErrNotFound
}

func (a accountStore) PruneEntries(_ context.Context, userID uuid.UUID, before int64) (int, error) {
	defer a.lock()()
	n := len(a.data().entries)
	a.data().entries = slices.DeleteFunc(a.data().entries, func(e account.Entry) bool { return e.UserID == userID && e.Generation < before })
	return n - len(a.data().entries), nil
}

// AddPasskey implements account.Store: of keys set up, as the passkey's
// foreign key asks.
func (a accountStore) AddPasskey(_ context.Context, userID uuid.UUID, pk account.Passkey) error {
	defer a.lock()()
	k, ok := a.data().keys[userID]
	if !ok {
		return errNoRow
	}
	k.Passkeys = append(slices.DeleteFunc(slices.Clone(k.Passkeys), func(o account.Passkey) bool { return slices.Equal(o.CredentialID, pk.CredentialID) }), pk)
	a.data().keys[userID] = k
	return nil
}

// AppendEntry implements account.Store: ErrConflict for a taken id or
// a dedupe the generation keeps, as the unique keys refuse them.
func (a accountStore) AppendEntry(_ context.Context, e account.Entry) error {
	defer a.lock()()
	if slices.ContainsFunc(a.data().entries, func(o account.Entry) bool {
		return o.ID == e.ID || o.UserID == e.UserID && o.Generation == e.Generation && bytes.Equal(o.Dedupe, e.Dedupe)
	}) {
		return encryption.ErrConflict
	}
	a.data().entries = append(a.data().entries, e)
	return nil
}

func (a accountStore) CountEntries(_ context.Context, userID uuid.UUID, generation int64) (int, error) {
	defer a.lock()()
	return len(slices.DeleteFunc(slices.Clone(a.data().entries), func(e account.Entry) bool {
		return e.UserID != userID || generation >= 0 && e.Generation != generation
	})), nil
}

// Entries implements account.Store: by id, a page at most MaxEntryPage.
func (a accountStore) Entries(_ context.Context, userID, after uuid.UUID, limit int) ([]account.Entry, error) {
	defer a.lock()()
	var out []account.Entry
	for _, e := range a.data().entries {
		if e.UserID == userID && e.ID.Compare(after) > 0 {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b account.Entry) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, account.MaxEntryPage, len(out))], nil
}

// EraseKeys implements account.Store: the devices are revoked now, unless
// they were before, and lose their names.
func (a accountStore) EraseKeys(_ context.Context, userID uuid.UUID) error {
	defer a.lock()()
	d := a.data()
	delete(d.keys, userID)
	d.entries = slices.DeleteFunc(d.entries, func(e account.Entry) bool { return e.UserID == userID })
	now := time.Now()
	for id, dev := range d.devices {
		if dev.UserID == userID {
			a.revoke(id, now)
			dev = d.devices[id]
			dev.Name = ""
			d.devices[id] = dev
		}
	}
	return nil
}

// FillEntries gives userID's generation n entries directly, without the
// service: a test of the generation's limit fills it in one step, as an
// append each copies the whole state.
func (s *Store) FillEntries(userID uuid.UUID, generation int64, n int) {
	defer s.m.Lock()()
	d := s.data()
	for i := range n {
		d.entries = append(d.entries, account.Entry{
			ID: uuid.NewV7(), UserID: userID, Generation: generation, Dedupe: []byte(fmt.Sprint("fill", i)), Data: []byte("e"),
		})
	}
}

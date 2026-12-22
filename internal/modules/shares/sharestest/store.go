// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package sharestest has the shares module's fakes: a store in memory,
// the people and the workspace the other side is told of.
package sharestest

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

type data struct {
	shares     map[uuid.UUID]shares.Share
	shareSends map[uuid.UUID]shares.ShareDelivery
	receipts   map[[2]uuid.UUID]time.Time // by share and event
	events     []uuid.UUID                // the channels told share.changed
}

func (d data) clone() data {
	return data{maps.Clone(d.shares), maps.Clone(d.shareSends), maps.Clone(d.receipts), slices.Clone(d.events)}
}

// Store is an in-memory shares.Store. InTx works on a copy and keeps it
// only when fn succeeds, like a transaction.
type Store struct {
	mu   *sync.Mutex
	d    *data
	inTx bool
}

// errNoShare is the fake's answer to a delivery or receipt of a share
// that is not there, which the tables' foreign keys refuse.
var errNoShare = errors.New("sharestest: no such share")

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, d: &data{
		shares: map[uuid.UUID]shares.Share{}, shareSends: map[uuid.UUID]shares.ShareDelivery{}, receipts: map[[2]uuid.UUID]time.Time{},
	}}
}

func (s *Store) lock() func() {
	if s.inTx {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements shares.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, shares.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := s.d.clone()
	if err := fn(ctx, &Store{mu: s.mu, d: &copied, inTx: true}); err != nil {
		return err
	}
	*s.d = copied
	return nil
}

// Emit implements shares.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, channelID uuid.UUID) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	defer s.lock()()
	s.d.events = append(s.d.events, channelID)
	return nil
}

// Events returns the channels told share.changed so far.
func (s *Store) Events() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.d.events)
}

// InsertShare implements shares.Store.
func (s *Store) InsertShare(_ context.Context, sh shares.Share) error {
	defer s.lock()()
	for _, other := range s.d.shares {
		if other.ChannelID == sh.ChannelID {
			return shares.ErrConflict
		}
	}
	s.d.shares[sh.ID] = sh
	return nil
}

// ShareByID implements shares.Store.
func (s *Store) ShareByID(_ context.Context, id uuid.UUID) (shares.Share, error) {
	defer s.lock()()
	sh, ok := s.d.shares[id]
	if !ok {
		return shares.Share{}, shares.ErrNotFound
	}
	return sh, nil
}

// ShareOfChannel implements shares.Store.
func (s *Store) ShareOfChannel(_ context.Context, channelID uuid.UUID) (shares.Share, error) {
	defer s.lock()()
	for _, sh := range s.d.shares {
		if sh.ChannelID == channelID {
			return sh, nil
		}
	}
	return shares.Share{}, shares.ErrNotFound
}

// Shares implements shares.Store.
func (s *Store) Shares(context.Context) ([]shares.Share, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.d.shares), func(a, b shares.Share) int { return a.ID.Compare(b.ID) }), nil
}

// ActivateShare implements shares.Store.
func (s *Store) ActivateShare(_ context.Context, sh shares.Share) error {
	defer s.lock()()
	old, ok := s.d.shares[sh.ID]
	if !ok || old.State != shares.ShareInvited {
		return shares.ErrNotFound
	}
	old.State, old.AccountID, old.ConnectedAt = shares.ShareActive, sh.AccountID, sh.ConnectedAt
	old.PeerURL, old.PeerShareID, old.PeerName, old.PeerProtocolVersion = sh.PeerURL, sh.PeerShareID, sh.PeerName, sh.PeerProtocolVersion
	old.CodeHash, old.ExpiresAt = nil, nil
	s.d.shares[sh.ID] = old
	return nil
}

// DeleteShare implements shares.Store, with the share's deliveries and
// receipts.
func (s *Store) DeleteShare(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.d.shares, id)
	maps.DeleteFunc(s.d.shareSends, func(_ uuid.UUID, d shares.ShareDelivery) bool { return d.ShareID == id })
	maps.DeleteFunc(s.d.receipts, func(k [2]uuid.UUID, _ time.Time) bool { return k[0] == id })
	return nil
}

// QueueShareDelivery implements shares.Store: a new delivery is pending,
// created and changed when it is due.
func (s *Store) QueueShareDelivery(_ context.Context, d shares.ShareDelivery) error {
	defer s.lock()()
	if _, ok := s.d.shares[d.ShareID]; !ok {
		return errNoShare
	}
	at := *d.NextAttemptAt
	for id, other := range s.d.shareSends {
		if other.Status == egress.DeliveryPending && other.ShareID == d.ShareID && other.Kind == d.Kind && other.SubjectID == d.SubjectID {
			other.NextAttemptAt, other.UpdatedAt = &at, at
			s.d.shareSends[id] = other
			return nil
		}
	}
	s.d.shareSends[d.ID] = shares.ShareDelivery{
		ID: d.ID, ShareID: d.ShareID, Kind: d.Kind, SubjectID: d.SubjectID,
		Status: egress.DeliveryPending, NextAttemptAt: &at, CreatedAt: at, UpdatedAt: at,
	}
	return nil
}

// ClaimShareDelivery implements shares.Store.
func (s *Store) ClaimShareDelivery(_ context.Context, now, leaseUntil time.Time) (shares.ShareDelivery, bool, error) {
	defer s.lock()()
	var due []shares.ShareDelivery
	for _, d := range s.d.shareSends {
		if d.Status == egress.DeliveryPending && !d.NextAttemptAt.After(now) {
			due = append(due, d)
		}
	}
	if len(due) == 0 {
		return shares.ShareDelivery{}, false, nil
	}
	d := slices.MinFunc(due, func(a, b shares.ShareDelivery) int {
		if c := a.NextAttemptAt.Compare(*b.NextAttemptAt); c != 0 {
			return c
		}
		return a.ID.Compare(b.ID)
	})
	d.Attempts++
	d.NextAttemptAt = &leaseUntil
	if d.Error == shares.WaitingForUpdate {
		d.Error = ""
	}
	s.d.shareSends[d.ID] = d
	return d, true, nil
}

// FinishShareDelivery implements shares.Store: an outcome changes the
// status, the answer, the next attempt and the time of the change.
func (s *Store) FinishShareDelivery(_ context.Context, d shares.ShareDelivery, lease time.Time) error {
	defer s.lock()()
	old, ok := s.d.shareSends[d.ID]
	if !ok {
		return nil
	}
	if old.Status != egress.DeliveryPending || old.NextAttemptAt == nil || !old.NextAttemptAt.Equal(lease) {
		return batchworker.ErrLeaseLost
	}
	old.Status, old.Attempts, old.StatusCode, old.Error = d.Status, d.Attempts, d.StatusCode, d.Error
	old.NextAttemptAt, old.UpdatedAt = d.NextAttemptAt, d.UpdatedAt
	s.d.shareSends[d.ID] = old
	return nil
}

// ShareDeliveryCounts implements shares.Store.
func (s *Store) ShareDeliveryCounts(_ context.Context, shareID uuid.UUID) (failed, waiting int, err error) {
	defer s.lock()()
	for _, d := range s.d.shareSends {
		switch {
		case d.ShareID != shareID:
		case d.Status == egress.DeliveryFailed:
			failed++
		case d.Status == egress.DeliveryPending && d.Error == shares.WaitingForUpdate:
			waiting++
		}
	}
	return failed, waiting, nil
}

// RaisePeerProtocolVersion implements shares.Store.
func (s *Store) RaisePeerProtocolVersion(_ context.Context, shareID uuid.UUID, version int, now time.Time) error {
	defer s.lock()()
	sh, ok := s.d.shares[shareID]
	if !ok || max(sh.PeerProtocolVersion, 1) >= version {
		return nil
	}
	sh.PeerProtocolVersion = version
	s.d.shares[shareID] = sh
	for id, d := range s.d.shareSends {
		if d.ShareID == shareID && d.Status == egress.DeliveryPending && d.Error == shares.WaitingForUpdate {
			d.NextAttemptAt = &now
			s.d.shareSends[id] = d
		}
	}
	return nil
}

// ShareMessageSent implements shares.Store.
func (s *Store) ShareMessageSent(_ context.Context, shareID, messageID uuid.UUID) (bool, error) {
	defer s.lock()()
	for _, d := range s.d.shareSends {
		if d.ShareID == shareID && d.Kind == shares.ShareMessage && d.SubjectID == messageID && d.Status == egress.DeliveryDelivered {
			return true, nil
		}
	}
	return false, nil
}

// history reports whether d delivered a message older than its share, by
// the time in the message's id.
func (s *Store) history(d shares.ShareDelivery) bool {
	connected := s.d.shares[d.ShareID].ConnectedAt
	ms := binary.BigEndian.Uint64(append([]byte{0, 0}, d.SubjectID[:6]...))
	return d.Kind == shares.ShareMessage && d.Status == egress.DeliveryDelivered && connected != nil &&
		ms < uint64(connected.UnixMilli()) //nolint:gosec // a time after 1970
}

// DeleteShareDeliveriesBefore implements shares.Store.
func (s *Store) DeleteShareDeliveriesBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	maps.DeleteFunc(s.d.shareSends, func(_ uuid.UUID, d shares.ShareDelivery) bool {
		gone := d.Status != egress.DeliveryPending && d.CreatedAt.Before(t) && !s.history(d)
		if gone {
			n++
		}
		return gone
	})
	return n, nil
}

// ShareDeliveries returns every share delivery, oldest first.
func (s *Store) ShareDeliveries() []shares.ShareDelivery {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.d.shareSends), func(a, b shares.ShareDelivery) int { return a.ID.Compare(b.ID) })
}

// ReceiveShareEvent implements shares.Store.
func (s *Store) ReceiveShareEvent(_ context.Context, shareID, eventID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	if _, ok := s.d.shares[shareID]; !ok {
		return false, errNoShare
	}
	key := [2]uuid.UUID{shareID, eventID}
	if _, seen := s.d.receipts[key]; seen {
		return false, nil
	}
	s.d.receipts[key] = at
	return true, nil
}

// DeleteShareReceiptsBefore implements shares.Store.
func (s *Store) DeleteShareReceiptsBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	maps.DeleteFunc(s.d.receipts, func(_ [2]uuid.UUID, at time.Time) bool {
		gone := at.Before(t)
		if gone {
			n++
		}
		return gone
	})
	return n, nil
}

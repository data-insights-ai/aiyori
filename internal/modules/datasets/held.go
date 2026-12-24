// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// KeptRow is a row with where it is or was: what retention and a legal
// hold's export read, and what a hold keeps of a row that went.
type KeptRow struct {
	Row
	ChannelID uuid.UUID
	Name      string
	// RemovedAt is when it was replaced or removed; zero while it is there.
	RemovedAt time.Time
	// Waits says it is no row yet but a write that waits for a person, ID
	// its effect id: HeldWaiting has its rows, up to 2 MB of each.
	Waits bool
}

// HeldQuery is what a hold covers of a channel: the whole of it, or the
// rows its custodians' rights wrote, within From and To (zero for no
// bound).
type HeldQuery struct {
	ChannelID    uuid.UUID
	WholeChannel bool
	People       []uuid.UUID
	From, To     time.Time
}

// scope is what the holds in force keep; the caller took the lock
// (LockHolds) before it reads what it removes.
func (s *Service) scope(ctx context.Context) (records.HeldScope, error) {
	if s.holds == nil {
		return records.HeldScope{}, errNoHolds
	}
	return s.holds.HeldScope(ctx)
}

func covers(h records.HeldScope, channelID uuid.UUID, r Row) bool {
	return slices.Contains(h.Channels, channelID) || r.By != uuid.UUID{} && slices.Contains(h.Custodians, r.By)
}

// keep copies those of rows a legal hold covers, in the transaction that
// removes them. The removal goes on as without a hold, so nobody learns of
// one from the data set.
func (s *Service) keep(ctx context.Context, tx Store, d DataSet, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	h, err := s.scope(ctx)
	if err != nil {
		return err
	}
	var kept []KeptRow
	for _, r := range rows {
		if covers(h, d.ChannelID, r) {
			kept = append(kept, KeptRow{Row: r, ChannelID: d.ChannelID, Name: d.Name, RemovedAt: s.now()})
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return tx.Keep(ctx, kept)
}

// ScopeOf is what one hold covers; chat's records.Service answers it.
type ScopeOf interface {
	ScopeOf(ctx context.Context, hold chat.Hold) (records.HeldScope, error)
}

// HeldPage is how many rows a page of HeldRows holds at most.
const HeldPage = 500

// HeldRows lists the rows hold covers of a channel, whoever may read the
// data sets, as they are and as they were, and the writes that wait, behind
// the cursor after. It checks no caller; the hold's export does.
func (s *Service) HeldRows(ctx context.Context, hold chat.Hold, scope records.HeldScope, channelID, after uuid.UUID) ([]KeptRow, error) {
	return s.store.HeldRows(ctx, HeldQuery{
		ChannelID: channelID, WholeChannel: slices.Contains(scope.Channels, channelID), People: scope.Custodians, From: hold.From, To: hold.To,
	}, after, HeldPage)
}

// HeldWaiting are the rows of a write HeldRows listed; ErrNotFound when it
// waits no more, and what a hold covers of it is among the later rows.
func (s *Service) HeldWaiting(ctx context.Context, id uuid.UUID) ([]Cells, error) {
	w, err := s.store.PendingByID(ctx, id)
	return w.Rows, err
}

// HeldChannels lists the channels with rows scope may cover. It checks no
// caller.
func (s *Service) HeldChannels(ctx context.Context, scope records.HeldScope) ([]uuid.UUID, error) {
	return s.store.HeldChannels(ctx, scope)
}

// ReleaseKept removes the copies no hold covers any more; the retention
// sweep calls it.
func (s *Service) ReleaseKept(ctx context.Context) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		h, err := s.scope(ctx)
		if err != nil {
			return err
		}
		return tx.ReleaseKept(ctx, h)
	})
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A person's data and retention (ADR 0016). None of it checks a caller;
// compliance does.

const (
	exportPage  = 500
	expireBatch = 500
)

// CreatedBy lists the data sets a person created, for their export, each
// as they may see it now: restricted once they left its channel or its
// readers.
func (s *Service) CreatedBy(ctx context.Context, person uuid.UUID) ([]View, error) {
	created, err := s.store.CreatedBy(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(created))
	for i, d := range created {
		out[i] = View{DataSet: d, State: StateRestricted}
		err := s.chat.Readable(ctx, person, d.ChannelID)
		if chat.Unreadable(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ok, err := s.chosen(ctx, person, d)
		if err != nil {
			return nil, err
		}
		if ok {
			out[i].State, out[i].Manages = StateReady, true
		}
	}
	return out, nil
}

// RowsBy goes through the rows written with a person's rights, a page at a
// time.
func (s *Service) RowsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Row, error] {
	return func(yield func(Row, error) bool) {
		for after := (uuid.UUID{}); ; {
			page, err := s.store.RowsBy(ctx, person, after, exportPage)
			if err != nil {
				yield(Row{}, err)
				return
			}
			for _, r := range page {
				if !yield(r, nil) {
					return
				}
				after = r.ID
			}
			if len(page) < exportPage {
				return
			}
		}
	}
}

// ErasePerson makes data sets and rows name a deleted account no more;
// the rows stay, as a channel's messages do. One a legal hold covers keeps
// the name until no hold does (ForgetErased).
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		if err := tx.Forget(ctx, person); err != nil {
			return err
		}
		return s.forgetWriters(ctx, tx, []uuid.UUID{person})
	})
}

func (s *Service) forgetWriters(ctx context.Context, tx Store, people []uuid.UUID) error {
	h, err := s.scope(ctx)
	if err != nil {
		return err
	}
	people = slices.DeleteFunc(slices.Clone(people), func(id uuid.UUID) bool { return slices.Contains(h.Custodians, id) })
	if len(people) == 0 {
		return nil
	}
	return tx.ForgetWriters(ctx, people, h.Channels)
}

// ForgetErased finishes the erasures a legal hold held back.
func (s *Service) ForgetErased(ctx context.Context, people identity.Erasures) error {
	sweep := identity.ErasedSweep{Erasures: people, Named: s.store.NamedPeople, Demo: s.demo}
	_, err := sweep.Forget(ctx, func(ctx context.Context, gone []uuid.UUID) (int, error) {
		return 0, s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
			if err := tx.LockHolds(ctx); err != nil {
				return err
			}
			return s.forgetWriters(ctx, tx, gone)
		})
	})
	return err
}

// Expire removes the rows last written before a time, in one channel
// unless it is zero, but for those a legal hold covers, and the writes that
// wait for a person since before it; it returns how many rows.
func (s *Service) Expire(ctx context.Context, before time.Time, channelID uuid.UUID) (int, error) {
	if err := s.expirePending(ctx, before, channelID); err != nil {
		return 0, err
	}
	n := 0
	for after := (uuid.UUID{}); ; {
		page, gone, err := s.expireOnce(ctx, before, channelID, after)
		n += gone
		if err != nil || len(page) < expireBatch {
			return n, err
		}
		after = page[len(page)-1].ID
	}
}

func (s *Service) expirePending(ctx context.Context, before time.Time, channelID uuid.UUID) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		h, err := s.scope(ctx)
		if err != nil {
			return err
		}
		channels, err := tx.ExpirePending(ctx, before, channelID, h)
		if err != nil {
			return err
		}
		events := make([]Event, 0, len(channels))
		for _, c := range sorted(channels) {
			events = append(events, Event{ChannelID: c})
		}
		return emitAll(ctx, tx, events)
	})
}

func (s *Service) expireOnce(ctx context.Context, before time.Time, channelID, after uuid.UUID) (page []KeptRow, gone int, err error) {
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		var err error
		if page, err = tx.Expiring(ctx, before, channelID, after, expireBatch); err != nil || len(page) == 0 {
			return err
		}
		h, err := s.scope(ctx)
		if err != nil {
			return err
		}
		ids, events := uncovered(h, page)
		if len(ids) == 0 {
			return nil
		}
		if err := tx.DeleteRows(ctx, ids); err != nil {
			return err
		}
		gone = len(ids)
		return emitAll(ctx, tx, events)
	})
	return page, gone, err
}

// uncovered are the rows of page no hold keeps, and what to tell of their
// data sets.
func uncovered(h records.HeldScope, page []KeptRow) (ids []uuid.UUID, events []Event) {
	for _, r := range page {
		if covers(h, r.ChannelID, r.Row) {
			continue
		}
		ids = append(ids, r.ID)
		if e := (Event{ChannelID: r.ChannelID, DataSetID: r.DataSetID}); !slices.Contains(events, e) {
			events = append(events, e)
		}
	}
	return ids, events
}

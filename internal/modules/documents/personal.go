// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// CreatedBy lists the documents a person created, for their export (ADR
// 0016). Like the others here it checks no caller; compliance does.
func (s *Service) CreatedBy(ctx context.Context, person uuid.UUID) ([]Document, error) {
	return s.store.CreatedBy(ctx, person)
}

// CommitsBy goes through the commits a person sent that are still kept, a
// few at a time: together they may be larger than the memory.
func (s *Service) CommitsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Commit, error] {
	return func(yield func(Commit, error) bool) {
		var after Commit
		for {
			page, err := s.store.CommitsBy(ctx, person, after, exportPage)
			if err != nil {
				yield(Commit{}, err)
				return
			}
			for _, c := range page {
				if !yield(c, nil) {
					return
				}
				after = c
			}
			if len(page) < exportPage {
				return
			}
		}
	}
}

// SealedBy goes through what a person's devices sealed for documents of
// end-to-end encrypted conversations, still kept, as ciphertext.
func (s *Service) SealedBy(ctx context.Context, person uuid.UUID) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		var after Entry
		for {
			page, err := s.store.SealedBy(ctx, person, after, personalPage)
			if err != nil {
				yield(Entry{}, err)
				return
			}
			for _, e := range page {
				if !yield(e, nil) {
					return
				}
				after = e
			}
			if len(page) < personalPage {
				return
			}
		}
	}
}

// MarkDue asks the members' devices for a snapshot of each sealed document
// whose last one is older than half its conversation's retention period, if
// the text changed since: so a later snapshot always covers what retention
// deletes. It checks no caller; compliance does.
func (s *Service) MarkDue(ctx context.Context, now time.Time, expiries []records.Expiry) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var events []Event
		for _, e := range expiries {
			ds, err := tx.MarkDue(ctx, e.Channel, now.Add(-now.Sub(e.Before)/2))
			if err != nil {
				return err
			}
			for _, d := range ds {
				events = append(events, d.event(Due))
			}
		}
		return emit(ctx, tx, events)
	})
}

// ErasePerson makes documents and commits name a deleted account no more;
// their text stays, as a channel's messages do.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.store.ErasePerson(ctx, person)
}

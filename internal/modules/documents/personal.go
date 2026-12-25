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
	created, err := s.store.CreatedBy(ctx, person)
	if err != nil {
		return nil, err
	}
	return s.sealings(ctx, created)
}

// CommitsBy goes through the commits a person sent that are still kept, a
// few at a time: together they may be larger than the memory.
func (s *Service) CommitsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Commit, error] {
	return pages(exportPage, func(after Commit) ([]Commit, error) { return s.store.CommitsBy(ctx, person, after, exportPage) })
}

// VersionsBy goes through the versions kept that a person is an author of,
// without their text, a few at a time.
func (s *Service) VersionsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Version, error] {
	return pages(exportPage, func(after Version) ([]Version, error) { return s.store.VersionsBy(ctx, person, after, exportPage) })
}

// SealedBy goes through what a person's devices sealed for documents of
// end-to-end encrypted conversations, still kept, as ciphertext.
func (s *Service) SealedBy(ctx context.Context, person uuid.UUID) iter.Seq2[Entry, error] {
	return pages(sealedPage, func(after Entry) ([]Entry, error) { return s.store.SealedBy(ctx, person, after, sealedPage) })
}

// EditsBy goes through automation's edits a person asked for or accepted.
func (s *Service) EditsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Edit, error] {
	return pages(exportPage, func(after Edit) ([]Edit, error) { return s.store.EditsBy(ctx, person, after.ID, exportPage) })
}

// pages goes through what load reads behind the last one, up to full at a
// time.
func pages[T any](full int, load func(after T) ([]T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var after T
		for {
			page, err := load(after)
			if err != nil {
				var none T
				yield(none, err)
				return
			}
			for _, one := range page {
				if !yield(one, nil) {
					return
				}
				after = one
			}
			if len(page) < full {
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

// ErasePerson makes documents, commits, versions, edits and the policy name a
// deleted account no more; their text stays, as a channel's messages do. A
// document a legal hold covers keeps the names, and it returns how many of
// those there are, which the erasure names (GDPR Art. 17(3)(e));
// ForgetErased finishes once no hold keeps them.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) (int, error) {
	return s.forget(ctx, []uuid.UUID{person})
}

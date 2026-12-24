// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"iter"
	"uuid"
)

// CreatedBy lists the documents a person created, for their export (ADR
// 0016). Like the others here it checks no caller; compliance does.
func (s *Service) CreatedBy(ctx context.Context, person uuid.UUID) ([]Document, error) {
	return s.store.CreatedBy(ctx, person)
}

// CommitsBy goes through the commits a person sent that are still kept, a
// few at a time: together they may be larger than the memory.
func (s *Service) CommitsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Commit, error] {
	return pages(func(after Commit) ([]Commit, error) { return s.store.CommitsBy(ctx, person, after, exportPage) })
}

// VersionsBy goes through the versions kept that a person is an author of,
// without their text, a few at a time.
func (s *Service) VersionsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Version, error] {
	return pages(func(after Version) ([]Version, error) { return s.store.VersionsBy(ctx, person, after, exportPage) })
}

// EditsBy goes through automation's edits a person asked for or accepted.
func (s *Service) EditsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Edit, error] {
	return pages(func(after Edit) ([]Edit, error) { return s.store.EditsBy(ctx, person, after.ID, exportPage) })
}

// pages goes through what load reads behind the last one, up to exportPage
// at a time.
func pages[T any](load func(after T) ([]T, error)) iter.Seq2[T, error] {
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
			if len(page) < exportPage {
				return
			}
		}
	}
}

// ErasePerson makes documents, commits, versions, edits and the policy name a
// deleted account no more; their text stays, as a channel's messages do. A
// document a legal hold covers keeps the names, and it returns how many of
// those there are, which the erasure names (GDPR Art. 17(3)(e));
// ForgetErased finishes once no hold keeps them.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) (int, error) {
	return s.forget(ctx, []uuid.UUID{person})
}

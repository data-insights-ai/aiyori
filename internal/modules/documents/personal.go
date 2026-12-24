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

// VersionsBy goes through the versions kept that a person is an author of,
// without their text, a few at a time.
func (s *Service) VersionsBy(ctx context.Context, person uuid.UUID) iter.Seq2[Version, error] {
	return func(yield func(Version, error) bool) {
		var after Version
		for {
			page, err := s.store.VersionsBy(ctx, person, after, exportPage)
			if err != nil {
				yield(Version{}, err)
				return
			}
			for _, v := range page {
				if !yield(v, nil) {
					return
				}
				after = v
			}
			if len(page) < exportPage {
				return
			}
		}
	}
}

// ErasePerson makes documents, commits, versions and the policy name a
// deleted account no more; their text stays, as a channel's messages do. A
// document a legal hold covers keeps the names, and it returns how many of
// those there are, which the erasure names (GDPR Art. 17(3)(e));
// ForgetErased finishes once no hold keeps them.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) (int, error) {
	return s.forget(ctx, []uuid.UUID{person})
}

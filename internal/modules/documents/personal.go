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

// ErasePerson makes documents and commits name a deleted account no more;
// their text stays, as a channel's messages do.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.store.ErasePerson(ctx, person)
}

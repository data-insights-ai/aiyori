// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"uuid"
)

// PersonalData is what the module keeps of one person: the documents they
// created and the commits they sent that are still kept.
type PersonalData struct {
	Documents []Document
	Commits   []Commit
}

// AllOf reads everything of one person for their export (ADR 0016). It
// checks no caller; compliance does.
func (s *Service) AllOf(ctx context.Context, person uuid.UUID) (PersonalData, error) {
	created, err := s.store.CreatedBy(ctx, person)
	if err != nil {
		return PersonalData{}, err
	}
	commits, err := s.store.CommitsBy(ctx, person)
	return PersonalData{Documents: created, Commits: commits}, err
}

// ErasePerson makes documents and commits name a deleted account no more;
// their text stays, as a channel's messages do. It checks no caller;
// compliance does.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.store.ErasePerson(ctx, person)
}

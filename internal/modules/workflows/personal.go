// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// PersonalData is what the module keeps of a person for their export
// (docs/adr/0016-retention-and-personal-data.md): the workflows they own
// and the versions they wrote, which erasure unnames.
func (s *Service) PersonalData(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	owned, err := s.p.Store.OwnedBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	written, err := s.p.Store.VersionsBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	return PersonalData{Workflows: owned, Versions: written}, nil
}

// ErasePerson deletes the person's own workflows with their runs, which
// go with the account (ADR 0037, "Identity"), pauses the channels'
// workflows they own, which are their channels' and stay, and takes the
// person's id off them and off the versions they wrote. A workflow
// without owner acts for nobody until a manager enables it again and
// becomes its owner.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	paused, deleted, err := s.p.Store.ErasePerson(ctx, userID, s.p.Now(), s.p.Held)
	if err != nil {
		return err
	}
	for _, w := range paused {
		s.record(ctx, identity.Principal{}, audit.WorkflowPaused, w)
	}
	for _, w := range deleted {
		s.record(ctx, identity.Principal{}, audit.WorkflowDeleted, w)
	}
	return nil
}

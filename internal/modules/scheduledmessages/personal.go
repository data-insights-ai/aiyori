// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"fmt"
	"uuid"
)

// AllOf is every scheduled or failed message of the person, for their
// export. It checks no caller: compliance asks.
func (s *Service) AllOf(ctx context.Context, userID uuid.UUID) ([]Scheduled, error) {
	m, err := s.store.AllOf(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read personal data: %w", err)
	}
	return m, nil
}

// DeleteAllOf deletes the person's scheduled messages with their account,
// the proposals waiting for them and those they made as an account.
func (s *Service) DeleteAllOf(ctx context.Context, userID uuid.UUID) error {
	if err := s.store.ErasePerson(ctx, userID); err != nil {
		return fmt.Errorf("erase personal data: %w", err)
	}
	return nil
}

// ProposalsFor is every proposal waiting for the person, for their
// export. It checks no caller: compliance asks.
func (s *Service) ProposalsFor(ctx context.Context, ownerID uuid.UUID) ([]Proposal, error) {
	m, err := s.store.ProposalsFor(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("read personal data: %w", err)
	}
	return m, nil
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import (
	"context"
	"fmt"
	"uuid"
)

// AllOf is every reminder of the person, for their export. It checks no
// caller: compliance asks.
func (s *Service) AllOf(ctx context.Context, userID uuid.UUID) ([]Reminder, error) {
	r, err := s.store.AllOf(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read personal data: %w", err)
	}
	return r, nil
}

// DeleteAllOf deletes the person's reminders with their account.
func (s *Service) DeleteAllOf(ctx context.Context, userID uuid.UUID) error {
	if err := s.store.ErasePerson(ctx, userID); err != nil {
		return fmt.Errorf("erase personal data: %w", err)
	}
	return nil
}

// DueCount is how many of the caller's reminders are due, for the
// sidebar's summary; a key limited to channels counts those in them.
func (s *Service) DueCount(ctx context.Context) (int, error) {
	p, err := caller(ctx)
	if err != nil {
		return 0, err
	}
	return s.store.CountDue(ctx, p.UserID, p.Channels)
}

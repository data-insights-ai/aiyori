// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// PersonalKeys are a person's own AI keys, never their secrets, for their
// export. It checks no caller; compliance does
// (docs/adr/0016-retention-and-personal-data.md).
func (s *Service) PersonalKeys(ctx context.Context, userID uuid.UUID) ([]Key, error) {
	return s.store.Keys(ctx, runs.ScopePerson, []uuid.UUID{userID})
}

// ErasePerson deletes a deleted account's own AI keys and its limit; the
// runs they paid keep their sums for billing. It checks no caller.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	keys, err := s.PersonalKeys(ctx, userID)
	if err != nil {
		return fmt.Errorf("read the person's keys: %w", err)
	}
	for _, k := range keys {
		// No screen hears of it: the person's account is going.
		if err := s.store.DeleteKey(ctx, k.ID, assistant.Event{}); err != nil {
			return fmt.Errorf("delete key %s: %w", k.ID, err)
		}
	}
	// The admins' list of limits drops the person.
	ch, err := s.changed(ctx)
	if err != nil {
		return err
	}
	if err := s.store.DeletePersonLimit(ctx, userID, ch); err != nil && !errors.Is(err, assistant.ErrNotFound) {
		return fmt.Errorf("delete the person's limit: %w", err)
	}
	return nil
}

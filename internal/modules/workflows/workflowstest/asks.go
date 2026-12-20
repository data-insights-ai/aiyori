// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// askRow is one person an ask waits for.
type askRow struct {
	workflows.Asked
	person uuid.UUID
}

// SetAsked implements workflows.AskStore; Told records whom it told.
func (s *Store) SetAsked(_ context.Context, a workflows.Asked, people []uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []askRow
	for _, row := range s.asks {
		switch {
		case row.MessageID != a.MessageID:
			kept = append(kept, row)
		case slices.Contains(people, row.person):
			kept = append(kept, row)
			people = slices.DeleteFunc(slices.Clone(people), func(id uuid.UUID) bool { return id == row.person })
		default:
			s.Told = append(s.Told, row.person)
		}
	}
	for _, person := range people {
		kept = append(kept, askRow{Asked: a, person: person})
		s.Told = append(s.Told, person)
	}
	s.asks = kept
	return nil
}

// AskedOf implements workflows.AskStore.
func (s *Store) AskedOf(
	_ context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Asked, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Asked
	for _, row := range s.asks {
		behind := row.CreatedAt.After(afterAt) || row.CreatedAt.Equal(afterAt) && row.MessageID.Compare(afterID) > 0
		if row.person == person && behind && (channelID == (uuid.UUID{}) || row.ChannelID == channelID) && s.waits(row.Asked) {
			out = append(out, row.Asked)
		}
	}
	slices.SortFunc(out, func(a, b workflows.Asked) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.MessageID.Compare(b.MessageID)
	})
	return out[:min(limit, len(out))], nil
}

// AskedOne implements workflows.AskStore.
func (s *Store) AskedOne(_ context.Context, person, messageID uuid.UUID) (workflows.Asked, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.asks {
		if row.person == person && row.MessageID == messageID && s.waits(row.Asked) {
			return row.Asked, nil
		}
	}
	return workflows.Asked{}, workflows.ErrNotFound
}

// waits reports whether a's step is still its open run's current one.
func (s *Store) waits(a workflows.Asked) bool {
	for _, r := range s.runs {
		if r.ID == a.RunID {
			return r.EndedAt.IsZero() && s.current(r, a.MessageID)
		}
	}
	return false
}

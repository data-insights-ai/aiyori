// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

// OrganizationInstructions implements assistant.Store: without a row
// there are none.
func (s *Store) OrganizationInstructions(ctx context.Context) (string, error) {
	text, err := s.q(ctx).OrganizationInstructions(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return text, err
}

// SetOrganizationInstructions implements assistant.Store; everyone signed
// in reads them, so the event goes to all.
func (s *Store) SetOrganizationInstructions(ctx context.Context, text string, by uuid.UUID, at time.Time) error {
	ev := assistant.Event{Type: assistant.InstructionsChanged, Topics: []string{chat.PublicChannels}}
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		return q.SetOrganizationInstructions(ctx, gen.SetOrganizationInstructionsParams{Instructions: text, UpdatedBy: by, UpdatedAt: at})
	})
}

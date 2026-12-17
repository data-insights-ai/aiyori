// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Pause disables a workflow for the engine, with no caller: its owner
// lost the rights a step needs, or its runs failed in a row (ADR 0037,
// "Identity", "Limits"). The owner stays, so whoever enables it again
// takes it over; a workflow changed meanwhile is left as it is. The
// owner is told, once per reason and day.
func (s *Service) Pause(ctx context.Context, w Workflow, reason string) error {
	if !w.Enabled {
		return nil
	}
	next := w
	next.Enabled, next.UpdatedAt, next.PausedReason = false, s.p.Now(), reason
	ev := eventOf(next)
	ev.Notices = PausedNotice(w, reason, next.UpdatedAt)
	err := s.p.Store.Update(ctx, next, w, false, uuid.UUID{}, ev)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.m.Pauses.WithLabelValues(reason).Inc()
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPaused, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": w.ChannelID.String(), "reason": reason},
	})
	return nil
}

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
//
// A workspace workflow, which comes as it ran in one channel
// (Workflow.InChannel), pauses in that channel only for what is the
// channel's (pausesInChannel): its other channels go on. It has no owner
// to tell; the channel's list shows the pause.
func (s *Service) Pause(ctx context.Context, w Workflow, reason string) error {
	if !w.Enabled {
		return nil
	}
	if pausesInChannel(w, reason) {
		return s.pauseIn(ctx, w, reason)
	}
	channelID := w.ChannelID
	if w.Workspace() {
		w.ChannelID = uuid.UUID{} // as stored
	}
	next := w
	next.Enabled, next.UpdatedAt, next.PausedReason = false, s.p.Now(), reason
	ev, err := s.eventOf(ctx, next)
	if err != nil {
		return err
	}
	ev.Notices = PausedNotice(w, reason, next.UpdatedAt)
	err = s.p.Store.Update(ctx, next, w, false, uuid.UUID{}, ev)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.recordPause(ctx, w, channelID, reason)
	return nil
}

// pausesInChannel reports whether reason pauses a workspace workflow in
// the run's channel alone: what is that channel's (its billing, limits,
// runs failing there, the place lost) and not the workflow's own (its
// account disabled, a step kind the policy no longer allows).
func pausesInChannel(w Workflow, reason string) bool {
	return w.Workspace() && w.ChannelID != (uuid.UUID{}) && reason != ErrorAccountLost && reason != ErrorNotAllowed
}

// pauseIn pauses a workspace workflow in the channel w ran in.
func (s *Service) pauseIn(ctx context.Context, w Workflow, reason string) error {
	paused, err := s.p.Store.PauseIn(ctx, w.ID, w.ChannelID, reason, s.p.Now(), Event{ChannelID: w.ChannelID, WorkflowID: w.ID})
	if err != nil || !paused {
		return err
	}
	s.recordPause(ctx, w, w.ChannelID, reason)
	return nil
}

func (s *Service) recordPause(ctx context.Context, w Workflow, channelID uuid.UUID, reason string) {
	s.m.Pauses.WithLabelValues(reason).Inc()
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPaused, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": channelID.String(), "reason": reason},
	})
}

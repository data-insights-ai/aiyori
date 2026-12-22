// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Pause disables a workflow for the engine, with no caller: its owner
// lost the rights a step needs, or its runs failed in a row (docs/explanation/workflows.md,
// "Identity", "Limits"). The owner stays, so whoever enables it again
// takes it over; a workflow changed meanwhile is left as it is. The
// owner is told, once per reason and day; when it is the owner who is lost, so are the
// channel's other owners, any of whom may take the workflow over.
//
// A workspace workflow, which comes as it ran in one channel
// (Workflow.InChannel), pauses in that channel only for what is the
// channel's (pausesInChannel): its other channels go on. It has no owner
// to tell; the channel's list shows the pause. at is when the cause
// happened, before it was counted: an admin's resume there since wins.
func (s *Service) Pause(ctx context.Context, w Workflow, reason string, at time.Time) error {
	if !w.Enabled {
		return nil
	}
	if pausesInChannel(w, reason) {
		return s.pauseIn(ctx, w, reason, at)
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
	if reason == ErrorOwnerLost && w.ChannelID != (uuid.UUID{}) {
		owners, err := s.p.Chat.OwnerIDs(ctx, w.ChannelID)
		if err != nil {
			return err
		}
		ev.Notices = append(ev.Notices, ownerLostNotices(w, owners, next.UpdatedAt)...)
	}
	if ev.Notices, err = s.ToLiving(ctx, ev.Notices); err != nil {
		return err
	}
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

// pauseIn pauses a workspace workflow in the channel w ran in, unless it
// was resumed there at or after at.
func (s *Service) pauseIn(ctx context.Context, w Workflow, reason string, at time.Time) error {
	paused, err := s.p.Store.PauseIn(ctx, w.ID, w.ChannelID, reason, at, eventOf(w))
	if err != nil || !paused {
		return err
	}
	s.recordPause(ctx, w, w.ChannelID, reason)
	return nil
}

// ResumeIn resumes a workspace workflow in one channel it paused in alone
// (pauseIn), for an admin who reads the channel: it runs there again, its
// failed runs in a row there counted from now, and its other channels
// stay as they are. A channel it is not paused in is left so. A channel's
// workflow pauses as a whole, and enabling it resumes it; a workflow whose
// account an admin disabled stays paused, as enabling it is refused.
func (s *Service) ResumeIn(ctx context.Context, id, channelID uuid.UUID) (Workflow, error) {
	w, p, manage, err := s.read(ctx, id)
	switch {
	case err != nil:
		return Workflow{}, err
	case manage != nil:
		return Workflow{}, manage
	case !w.Workspace():
		return Workflow{}, fmt.Errorf("%w: a channel's workflow pauses as a whole; enable it", ErrConflict)
	}
	if _, _, err := s.reader(ctx, channelID); err != nil {
		return Workflow{}, err
	}
	if err := s.usableAccount(ctx, w); err != nil {
		return Workflow{}, err
	}
	here := w.InChannel(channelID)
	resumed, err := s.p.Store.ResumeIn(ctx, id, channelID, s.p.Now(), eventOf(here))
	if err != nil {
		return Workflow{}, err
	}
	if resumed {
		s.p.Audit.Record(ctx, audit.Entry{
			Action: audit.WorkflowEnabled, Target: "workflows/" + id.String(), Actor: p.UserID, KeyID: p.KeyID,
			Outcome: audit.OutcomeSuccess, Details: map[string]string{"channelId": channelID.String()},
		})
	}
	here.Manageable = true
	return here, nil
}

func (s *Service) recordPause(ctx context.Context, w Workflow, channelID uuid.UUID, reason string) {
	s.m.Pauses.WithLabelValues(reason).Inc()
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPaused, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": channelID.String(), "reason": reason},
	})
}

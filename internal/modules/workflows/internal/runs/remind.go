// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Reminders sets a person's reminders that another module decided on;
// the reminders module answers it.
type Reminders interface {
	// RemindFromWorkflow sets a reminder for person as the calling
	// workflow's account, named as its setter and held to its own bound;
	// in.ID makes it idempotent.
	RemindFromWorkflow(ctx context.Context, person uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error)
}

// remind sets a reminder for the person the step names, set by the
// workflow's account so the person sees that a workflow set it. The
// person must read the run's channel, as a mention there would reach
// them: a workflow reminds nobody outside the place it belongs to. The
// step's effect id is the reminder's, so a job that runs twice sets it
// once.
func (s *Service) remind(ctx context.Context, a act) (outcome, error) {
	person, err := targetOf(a, "personId")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a person the run does not hold fails the step
	}
	switch err := s.p.Chat.Readable(ctx, person, a.r.ChannelID); {
	case refused(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	as, failed, err := s.account(ctx, a, a.r.ChannelID)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	minutes, _ := a.step.Fields["inMinutes"].(float64)
	// A reminder is due after now: one "at once", or whose time passed
	// while the job waited, comes a minute from now.
	at := a.claim.StartedAt.Add(time.Duration(minutes) * time.Minute)
	if soon := a.now.Add(time.Minute); at.Before(soon) {
		at = soon
	}
	in := reminders.NewReminder{ID: a.claim.EffectID, Text: text, RemindAt: at}
	_, err = s.p.Reminders.RemindFromWorkflow(as, person, in)
	if errors.Is(err, reminders.ErrInvalidInput) || errors.Is(err, reminders.ErrForbidden) || errors.Is(err, reminders.ErrConflict) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	s.acted(ctx, a, a.r.ChannelID, map[string]string{"personId": person.String(), "reminderId": in.ID.String()})
	return outcome{values: map[string]string{}}, nil
}


// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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
	switch err := s.reminds(ctx, a, person); {
	case Refused(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	as, failed, err := s.setter(ctx, a)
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
	return outcome{values: map[string]string{}, acted: acted(a, a.r.ChannelID, map[string]string{"personId": person.String(), "reminderId": in.ID.String()})}, nil
}

// reminds is nil when the step may remind person: one who reads the
// run's channel, as a mention there would reach them. A person's own
// workflow, which has no channel, reminds its person, and anyone else
// only where they read the trigger's place.
func (s *Service) reminds(ctx context.Context, a act, person uuid.UUID) error {
	if !a.w.Personal() {
		return s.p.Chat.Readable(ctx, person, a.r.ChannelID)
	}
	if person == a.w.OwnerID {
		return nil
	}
	place, err := uuid.Parse(a.r.Data["trigger.place"])
	if err != nil {
		return chat.ErrForbidden
	}
	return s.p.Chat.Readable(ctx, person, place)
}

// setter is who sets a step's reminder: the workflow's own account, in
// the run's channel, or a person's own workflow's person.
func (s *Service) setter(ctx context.Context, a act) (context.Context, *outcome, error) {
	if a.w.Personal() {
		return a.owner, nil, nil
	}
	return s.account(ctx, a, a.r.ChannelID)
}

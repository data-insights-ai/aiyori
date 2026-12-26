// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// decisionDeadline is how long a step that waits for people (an ask, an
// entry's proposal) waits when it names no deadline (docs/explanation/workflows.md,
// "Timeouts": an approval 7 days).
const decisionDeadline = 7 * 24 * time.Hour

// deadlineOf is when a step that waits for people stops waiting, counted
// from when it started, so a run woken early or twice waits for the same
// time.
func deadlineOf(a act) time.Time {
	if minutes, ok := a.step.Fields["deadlineMinutes"].(float64); ok {
		return a.claim.StartedAt.Add(time.Duration(minutes) * time.Minute)
	}
	return a.claim.StartedAt.Add(decisionDeadline)
}

// Answered wakes the run whose ask posted messageID: someone answered its
// buttons (chat's interaction.answered). A message no run waits on wakes
// nothing.
func (s *Service) Answered(ctx context.Context, messageID uuid.UUID) error {
	_, err := s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// ask posts the step's question with a button per action to the people
// it names, as a post does, and waits: for the first answer, or with mode
// all for everyone's, until its deadline. Only the people named answer,
// each of whom must read the place. Each time the run wakes (an answer,
// the reminder's time, the deadline) the step reads the answers as the
// workflow's account, which sent the message: once done it closes the
// buttons and gives who answered first and with which action, or that it
// timed out. Past remindMinutes those who have not answered get a
// reminder of the message, once. Who can no longer read the place is not
// waited for; an answer they gave stays. A step that fails after it asked
// closes its buttons: nothing waits for them any more.
func (s *Service) ask(ctx context.Context, a act) (outcome, error) {
	out, err := s.askPeople(ctx, a)
	if err != nil || out.failed == "" {
		return out, err
	}
	if err := s.closeForm(ctx, a.w, a.r.ID, a.claim); err != nil {
		return outcome{}, err
	}
	if err := s.p.Store.SetAsked(ctx, workflows.Asked{MessageID: a.claim.EffectID, RunID: a.r.ID}, nil); err != nil {
		return outcome{}, err
	}
	return out, nil
}

func (s *Service) askPeople(ctx context.Context, a act) (outcome, error) {
	people, able, failed, err := s.askable(ctx, a)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	p, failed, err := s.postStep(ctx, a, "question", func(m *chat.NewMessage) {
		m.Interaction = &chat.NewInteraction{UI: ButtonRow(actionsOf(a)), People: people, PerPerson: a.step.Fields["mode"] == "all"}
	})
	if err != nil || failed != nil {
		return deref(failed), err
	}
	page, err := s.p.Chat.InteractionAnswers(p.as, p.m.ID, uuid.UUID{}, maxAnswers)
	if Refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return s.settleAsk(ctx, a, p, able, page.Items)
}

// settleAsk ends the ask posted as p with the answers so far, or waits on
// for those of able, who still read its place.
func (s *Service) settleAsk(ctx context.Context, a act, p posted, able []uuid.UUID, answers []chat.InteractionAnswer) (outcome, error) {
	deadline := deadlineOf(a)
	waiting := yetToAnswer(able, answers)
	done := len(answers) > 0 && (a.step.Fields["mode"] != "all" || len(waiting) == 0)
	late := !a.now.Before(deadline)
	if !done && !late && len(waiting) == 0 {
		// Everyone it asked is gone, and nobody answered.
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if done || late {
		waiting = nil
	}
	if done && a.question != (uuid.UUID{}) {
		// The run finds a call's question until the yes is with the call.
		return s.asked(ctx, a, p, answers, false)
	}
	// Whom it waits for find it among what waits for them (listProposals).
	if err := s.p.Store.SetAsked(ctx, askedFor(a, p), waiting); err != nil {
		return outcome{}, err
	}
	if waiting == nil {
		return s.asked(ctx, a, p, answers, !done)
	}
	return s.waitForAnswers(a, p, waiting, deadline)
}

// askedFor is the question a posted as p, as it waits for people.
func askedFor(a act, p posted) workflows.Asked {
	out := workflows.Asked{
		MessageID: p.m.ID, RunID: a.r.ID, ChannelID: p.place, ThreadRootID: p.m.ThreadRootID, AccountID: PosterID(a.w),
		CreatedAt: a.claim.StartedAt, ExpiresAt: deadlineOf(a),
	}
	if a.question != (uuid.UUID{}) {
		out.EffectID = a.claim.EffectID
	}
	return out
}

// yetToAnswer are those of people who gave no answer yet; nil for none.
func yetToAnswer(people []uuid.UUID, answers []chat.InteractionAnswer) []uuid.UUID {
	var out []uuid.UUID
	for _, person := range people {
		if !slices.ContainsFunc(answers, func(ans chat.InteractionAnswer) bool { return ans.UserID == person }) {
			out = append(out, person)
		}
	}
	return out
}

// maxAnswers reads every answer of an ask in one page: it names at most
// definition.MaxAnswerers.
const maxAnswers = 100

// askable is the people an ask names, once each, and those of them who
// read its place. Before the question is posted that must be everyone: a
// person outside the place could never answer, so the step fails rather
// than wait for nothing. Once it is, somebody who left takes nobody
// else's answer with them.
func (s *Service) askable(ctx context.Context, a act) (people, able []uuid.UUID, failed *outcome, err error) {
	failed = &outcome{failed: workflows.ErrorStepFailed}
	place, err := s.place(a)
	if err != nil {
		return nil, nil, failed, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	if people, err = named(a); err != nil {
		return nil, nil, failed, nil //nolint:nilerr // a person the run does not hold fails the step
	}
	for _, id := range people {
		err := s.p.Chat.Readable(ctx, id, place)
		if err != nil && !Refused(err) {
			return nil, nil, nil, err
		}
		if err == nil {
			able = append(able, id)
		}
	}
	if len(able) == len(people) {
		return people, able, nil, nil
	}
	_, err = s.p.Chat.Message(a.owner, a.messageID())
	if Refused(err) {
		return nil, nil, failed, nil // not asked yet
	}
	return people, able, nil, err
}

// named are the people an ask names, once each.
func named(a act) ([]uuid.UUID, error) {
	listed, _ := a.step.Fields["people"].([]any)
	people := make([]uuid.UUID, 0, len(listed))
	for _, item := range listed {
		v, _ := item.(string)
		id, err := uuid.Parse(resolved(a, v))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	return people, nil
}

// ButtonRow is a button per label, in a row; an answer's action is a<n>,
// the n-th label from one (LabelOf).
func ButtonRow(labels []any) rich.UI {
	row := rich.Component{ID: "root", Component: rich.ComponentRow}
	ui := rich.UI{Components: []rich.Component{row}}
	for i, l := range labels {
		label, _ := l.(string)
		id := "a" + strconv.Itoa(i+1)
		ui.Components[0].Children = append(ui.Components[0].Children, id)
		ui.Components = append(ui.Components, rich.Component{ID: id, Component: rich.ComponentButton, Label: label, Action: id})
	}
	return ui
}

// asked ends the ask: its buttons close, and it gives who answered first
// and the label of their action, or none, and whether it timed out.
func (s *Service) asked(ctx context.Context, a act, p posted, answers []chat.InteractionAnswer, timedOut bool) (outcome, error) {
	if _, err := s.p.Chat.UpdateInteraction(p.as, p.m.ID, chat.InteractionChange{Close: true}); err != nil && !Refused(err) {
		return outcome{}, err
	}
	key := "steps." + a.step.ID + "."
	p.values[key+"timedOut"] = strconv.FormatBool(timedOut)
	if len(answers) > 0 {
		first := answers[0]
		for _, ans := range answers[1:] {
			if ans.AnsweredAt.Before(first.AnsweredAt) {
				first = ans
			}
		}
		p.values[key+"answeredBy"] = first.UserID.String()
		p.values[key+"action"] = LabelOf(actionsOf(a), first.Action)
	}
	return outcome{values: p.values, acted: acted(a, p.place, map[string]string{"messageId": p.m.ID.String(), "answers": strconv.Itoa(len(answers))})}, nil
}

// actionsOf are the labels of an ask's buttons.
func actionsOf(a act) []any {
	labels, _ := a.step.Fields["actions"].([]any)
	return labels
}

// LabelOf is the label of an answer's action a<n>, "" for any other.
func LabelOf(labels []any, action string) string {
	var n int
	if _, err := fmt.Sscanf(action, "a%d", &n); err != nil || n < 1 || n > len(labels) {
		return ""
	}
	label, _ := labels[n-1].(string)
	return label
}

// waitForAnswers waits until the reminder's time, when it is still to
// come, else until the deadline; past the reminder's time it reminds
// those who have not answered, once per run, which the run keeps.
func (s *Service) waitForAnswers(a act, p posted, waiting []uuid.UUID, deadline time.Time) (outcome, error) {
	until := deadline
	minutes, ok := a.step.Fields["remindMinutes"].(float64)
	if !ok {
		return outcome{waitUntil: until, values: p.values}, nil
	}
	remindAt := a.claim.StartedAt.Add(time.Duration(minutes) * time.Minute)
	reminded := "run.reminded." + a.step.ID
	switch {
	case a.now.Before(remindAt) && remindAt.Before(deadline):
		until = remindAt
	case a.r.Data[reminded] == "" && a.now.Before(deadline):
		if err := s.remindToAnswer(a, p, waiting); err != nil {
			return outcome{}, err
		}
		p.values[reminded] = "true"
	}
	return outcome{waitUntil: until, values: p.values}, nil
}

// remindToAnswer reminds each person the ask waits for of its message, as the workflow's account. A reminder a bound refuses is left
// out: the ask still waits for its deadline.
func (s *Service) remindToAnswer(a act, p posted, waiting []uuid.UUID) error {
	for _, person := range waiting {
		in := reminders.NewReminder{
			ID: notify.DerivedID(a.claim.EffectID, "workflows.ask.remind", person), MessageID: p.m.ID, RemindAt: a.now.Add(time.Minute),
		}
		_, err := s.p.Reminders.RemindFromWorkflow(p.as, person, in)
		if err != nil && !errors.Is(err, reminders.ErrConflict) && !errors.Is(err, reminders.ErrForbidden) && !Refused(err) {
			return err
		}
	}
	return nil
}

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

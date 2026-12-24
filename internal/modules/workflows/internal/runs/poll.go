// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// PollClosed wakes the run whose poll step posted messageID: the poll
// closed (chat's poll.closed). A message no run waits on wakes nothing.
func (s *Service) PollClosed(ctx context.Context, messageID uuid.UUID) error {
	_, err := s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// MessageDeleted wakes the run whose poll step posted messageID: someone
// deleted the poll (chat's message.deleted). Any other message, and the
// message of another kind of step, wakes nothing.
func (s *Service) MessageDeleted(ctx context.Context, messageID uuid.UUID) error {
	r, err := s.p.Store.RunAtStep(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	steps, err := s.p.Store.RunSteps(ctx, r.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(steps, func(st workflows.StepRun) bool { return st.EffectID == messageID && st.Kind == "poll" }) {
		return nil
	}
	_, err = s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// poll asks the channel: it posts the step's question with a poll of its
// options, as a post does, closing at the step's deadline, and waits
// without a process until poll.closed or the round at the deadline wakes
// it. Each time it reads the poll as the workflow's account, which sent
// it; once closed, it gives the counts as chat has them at closing and
// the winner or the tie. The engine counts nothing itself (docs/explanation/documents-and-polls.md). At
// the deadline a poll chat's poll round has not closed yet the step
// closes, as its sender. A step that fails after it asked closes its poll.
func (s *Service) poll(ctx context.Context, a act) (outcome, error) {
	out, err := s.takePoll(ctx, a)
	if err != nil || out.failed == "" {
		return out, err
	}
	if err := s.closeForm(ctx, a.w, a.r.ID, a.claim); err != nil {
		return outcome{}, err
	}
	return out, nil
}

func (s *Service) takePoll(ctx context.Context, a act) (outcome, error) {
	deadline := deadlineOf(a)
	p, failed, err := s.postStep(ctx, a, "question", func(m *chat.NewMessage) {
		m.Poll = newPoll(a, deadline)
	})
	if err != nil || failed != nil {
		return deref(failed), err
	}
	m, err := s.p.Chat.Message(p.as, p.m.ID)
	switch {
	case Refused(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	}
	key := "steps." + a.step.ID + "."
	if m.Deleted() {
		// Someone deleted the poll: there is nothing left to count, and
		// posting it again would undo what they did.
		p.values[key+"deleted"] = "true"
		return outcome{values: p.values, acted: acted(a, p.place, map[string]string{"messageId": p.m.ID.String(), "deleted": "true"})}, nil
	}
	v := PollOf(m)
	if v != nil && v.ClosedAt == nil {
		if a.now.Before(deadline) {
			return outcome{waitUntil: deadline, values: p.values}, nil
		}
		m, err = s.p.Chat.UpdateInteraction(p.as, p.m.ID, chat.InteractionChange{Close: true})
		switch {
		case Refused(err):
			return outcome{failed: workflows.ErrorStepFailed}, nil
		case err != nil:
			return outcome{}, err
		}
		v = PollOf(m)
	}
	if v == nil {
		// The message is no poll (its poll gone): nothing to read.
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	p.values[key+"deleted"] = "false"
	Polled(p.values, key, *v)
	return outcome{values: p.values, acted: acted(a, p.place, map[string]string{
		"messageId": p.m.ID.String(), "voters": strconv.Itoa(v.Voters),
	})}, nil
}

// newPoll is the poll the step posts. A time already past is left out,
// as chat refuses it: a job that runs again after the deadline gets the
// poll it posted before, by its id, and closes it itself.
func newPoll(a act, deadline time.Time) *chat.NewPoll {
	labels, _ := a.step.Fields["options"].([]any)
	options := make([]string, 0, len(labels))
	for _, l := range labels {
		label, _ := l.(string)
		options = append(options, label)
	}
	multiple, _ := a.step.Fields["multiple"].(bool)
	votes, _ := a.step.Fields["votes"].(string)
	in := &chat.NewPoll{Options: options, Multiple: multiple, Votes: chat.PollVotes(votes)}
	if a.now.Before(deadline) {
		in.ClosesAt = &deadline
	}
	if minutes, ok := a.step.Fields["remindMinutes"].(float64); ok {
		if at := a.claim.StartedAt.Add(time.Duration(minutes) * time.Minute); a.now.Before(at) {
			in.RemindAt = &at
		}
	}
	return in
}

// PollOf is the poll of a message as its reader sees it, nil for a
// message that is none.
func PollOf(m chat.MessageView) *chat.PollView {
	if m.Interaction == nil {
		return nil
	}
	return m.Interaction.Poll
}

// Polled puts a closed poll's outcome into the step's results: its
// options and their counts as text, who voted, and the option with the
// most votes or a tie, by chat's one rule (polls.Decide): with no vote,
// or a secret ballot of too few voters, there is neither.
func Polled(values map[string]string, key string, v chat.PollView) {
	labels := make([]string, len(v.Options))
	counts := make([]string, len(v.Options))
	for i, o := range v.Options {
		labels[i] = o.Label
		counts[i] = o.Label + " " + strconv.Itoa(o.Votes)
	}
	r := polls.Decide(v.Ballot, v.Options, v.Voters)
	values[key+"options"] = strings.Join(labels, ", ")
	values[key+"counts"] = strings.Join(counts, ", ")
	values[key+"voters"] = strconv.Itoa(v.Voters)
	values[key+"tie"] = strconv.FormatBool(r.Tie)
	if r.Won {
		values[key+"winner"] = r.Winner.Label
	}
}

// postOnce posts msg as the workflow's account (as). A poll is posted
// once, for the owner: chat checks a poll's rules before it looks for the
// message's id, so a step woken, or a job run again, first reads the
// message it posted, and a rule changed since does not fail it. A new poll
// is the owner's to create (docs/explanation/workflows.md, "Identity"): the workspace's rule
// on who creates polls is checked for the owner (chat.PollsFor), whose
// rights the step acts with; posting there stays the account's. A
// workspace workflow has no owner and only admins write one, so its poll is
// the admins' to create.
func (s *Service) postOnce(as context.Context, a act, place uuid.UUID, msg chat.NewMessage) (chat.MessageView, error) {
	if msg.Poll == nil {
		return s.p.Chat.Post(as, place, msg)
	}
	m, err := s.p.Chat.Message(as, msg.ID)
	if err == nil {
		return m, nil
	}
	if !errors.Is(err, chat.ErrNotFound) {
		return chat.MessageView{}, err
	}
	creator, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return chat.MessageView{}, err
	}
	if a.w.Workspace() {
		creator = identity.Principal{UserID: a.w.AccountID, Role: identity.RoleAdmin}
	}
	return s.p.Chat.Post(chat.PollsFor(as, creator), place, msg)
}

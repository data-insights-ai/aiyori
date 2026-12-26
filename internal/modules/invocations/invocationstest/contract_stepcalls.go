// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// stepping: a step's calls are those of trigger workflow a message asked,
// read by agent since a time and, while open, by message; one is answered
// once, which names its reply, and only a member's lapses.
func stepping(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, channel, message := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	call := func(minute int) invocations.Invocation {
		i := invocation(agent, uuid.NewV7(), channel, minute)
		i.MessageID, i.ReplyID, i.Trigger, i.Member = message, uuid.NewV7(), invocations.TriggerWorkflow, true
		return i
	}
	old, member, visiting, hosted, mention := call(1), call(5), call(6), call(7), call(8)
	visiting.Member = false
	hosted.MessageID = uuid.UUID{}
	mention.Trigger = invocations.TriggerMention
	for _, i := range []invocations.Invocation{old, member, visiting, hosted, mention} {
		must(t, s.OpenInvocation(ctx, i))
	}
	got, err := s.StepCalls(ctx, agent, at(5))
	if err != nil || !slices.Equal(idsOf(got), []uuid.UUID{member.ID, visiting.ID}) {
		t.Errorf("the agent's calls since: %v, %v", idsOf(got), err)
	}
	questions, err := s.StepQuestions(ctx, []uuid.UUID{member.ID, hosted.ID, mention.ID, uuid.NewV7()})
	if err != nil || len(questions) != 1 || questions[member.ID] != message {
		t.Errorf("the calls' questions: %v, %v", questions, err)
	}
	answeredOnce(t, s, member)
	open, err := s.OpenStepCalls(ctx, message)
	if err != nil || !slices.Equal(idsOf(open), []uuid.UUID{old.ID, visiting.ID}) {
		t.Errorf("the message's open calls: %v, %v", idsOf(open), err)
	}
	lapsed, err := s.LapseStepCalls(ctx, at(20), at(21))
	if err != nil || !slices.Equal(lapsed, []uuid.UUID{old.ID}) {
		t.Errorf("lapsed %v, %v", lapsed, err)
	}
}

// answeredOnce: an open call takes one answer, which its reply's id then
// finds, in its conversation and for its agent.
func answeredOnce(t *testing.T, s invocations.Store, member invocations.Invocation) {
	ctx, reply, call := t.Context(), uuid.NewV7(), member.ID
	to := func(agent, channel, replyID uuid.UUID, minute int) uuid.UUID {
		got, err := s.AnswerTo(ctx, agent, channel, replyID, at(minute))
		must(t, err)
		return got
	}
	if got := to(member.AgentID, member.ChannelID, member.ReplyID, 5); got != (uuid.UUID{}) {
		t.Errorf("the answer to an open call: %v", got)
	}
	if ok, err := s.AnswerStepCall(ctx, call, reply, at(9)); err != nil || !ok {
		t.Errorf("answer: %v, %v", ok, err)
	}
	if ok, err := s.AnswerStepCall(ctx, call, uuid.NewV7(), at(10)); err != nil || ok {
		t.Errorf("a second answer: %v, %v", ok, err)
	}
	answered, err := s.Invocation(ctx, call)
	if err != nil || answered.Outcome != invocations.OutcomeAnswered || answered.Answer() != reply ||
		answered.ReplyID != member.ReplyID || !answered.ClosedAt.Equal(at(9)) {
		t.Errorf("answered %+v, %v", answered, err)
	}
	found := []uuid.UUID{
		to(member.AgentID, member.ChannelID, member.ReplyID, 5),
		// Another agent, conversation, reply or time finds none.
		to(uuid.NewV7(), member.ChannelID, member.ReplyID, 5), to(member.AgentID, uuid.NewV7(), member.ReplyID, 5),
		to(member.AgentID, member.ChannelID, uuid.NewV7(), 5), to(member.AgentID, member.ChannelID, member.ReplyID, 6),
	}
	if want := []uuid.UUID{reply, {}, {}, {}, {}}; !slices.Equal(found, want) {
		t.Errorf("answers found %v, want %v", found, want)
	}
}

func idsOf(list []invocations.Invocation) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, inv := range list {
		out[i] = inv.ID
	}
	return out
}

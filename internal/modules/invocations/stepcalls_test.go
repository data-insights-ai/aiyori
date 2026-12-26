// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// asked is a workflow's step's call of an agent that runs outside, a
// member or not, which waits for wait, with the service behind it and a
// clock the test moves.
func asked(t *testing.T, member bool, wait time.Duration) (*invocations.Service, *invocationstest.Store, invocations.Invocation, *time.Time) {
	t.Helper()
	w, in := external(t, invocations.Nobody, true, chat.KindPrivate)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store := invocationstest.NewStore()
	store.SetMentionWithoutMembership(true)
	e := invocations.Envelope{AgentID: in.AgentID, Version: invocations.EnvelopeVersion, OptedInBy: in.AskerID, OptedInAt: now}
	if err := store.OptIn(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	s := invocations.NewService(invocations.Ports{
		Store: store, People: w.people, Agents: w.agents, Webhooks: w.webhooks, Now: func() time.Time { return now },
	})
	in.Asked, in.Member, in.Until = chat.AskedByWorkflow, member, now.Add(wait)
	got, err := invocations.NewChat(s, func(string) bool { return true }).Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Fatalf("invoked %+v, %v", got, err)
	}
	call, ok, err := s.StepCall(t.Context(), in.AgentID, in.Message.ID)
	if err != nil || !ok || call.Member != member || call.Trigger != invocations.TriggerWorkflow || call.Outcome != "" {
		t.Fatalf("the step's call %+v, %t, %v", call, ok, err)
	}
	return s, store, call, &now
}

// The read handle of a step's call lives until the step's deadline, and
// MaxStepWait at the longest, whatever the step asks.
func TestAStepsCallReadsUntilTheStepStopsWaiting(t *testing.T) {
	for wait, want := range map[time.Duration]time.Duration{
		5 * time.Minute: 5 * time.Minute, 24 * time.Hour: 24 * time.Hour, 30 * 24 * time.Hour: invocations.MaxStepWait,
	} {
		_, store, call, _ := asked(t, false, wait)
		h, ok, err := store.HandleOf(t.Context(), call.ID)
		if err != nil || !ok || !h.ExpiresAt.Equal(call.CreatedAt.Add(want)) {
			t.Errorf("a wait of %s: %+v, %t, %v", wait, h, ok, err)
		}
	}
}

// An account that is no agent, as a workflow's own, is not asked by a step
// where it is a member either.
func TestAStepAsksNoAccountThatIsNoAgent(t *testing.T) {
	w, in := external(t, invocations.Nobody, true, chat.KindPrivate)
	a := w.agents[in.AgentID]
	a.Keyless = true
	w.agents[in.AgentID] = a
	port, store := opted(t, w, in, true)
	in.Asked, in.Member, in.AgentKind = chat.AskedByWorkflow, true, identity.KindService
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.NotAsked || len(store.Invocations()) != 0 {
		t.Errorf("%+v, %v, logged %+v", got, err, store.Invocations())
	}
}

// A member's delivery leaves the call open for its answer; one that never
// arrived ends it as agentUnreachable.
func TestAMembersStepCallStaysOpenOnceDelivered(t *testing.T) {
	for delivered, want := range map[bool]invocations.Outcome{true: "", false: invocations.OutcomeAgentUnreachable} {
		s, _, call, _ := asked(t, true, time.Hour)
		if err := s.Delivered(t.Context(), call.ID, delivered); err != nil {
			t.Fatal(err)
		}
		got, _, err := s.StepCall(t.Context(), call.AgentID, call.MessageID)
		if err != nil || got.Outcome != want {
			t.Errorf("delivered %t: %+v, %v", delivered, got, err)
		}
	}
}

// A member answers with its next message in the question's thread; one
// elsewhere, of another agent or before the question answers nothing, and
// neither does any once the call ended.
func TestAMemberAnswersInTheQuestionsThread(t *testing.T) {
	s, _, call, now := asked(t, true, time.Hour)
	*now = now.Add(time.Minute)
	p := invocations.Posted{Agent: call.AgentID, Channel: call.ChannelID, Thread: call.MessageID, Message: uuid.NewV7()}
	for name, other := range map[string]invocations.Posted{
		"another thread":       {Agent: p.Agent, Channel: p.Channel, Thread: uuid.NewV7(), Message: p.Message},
		"another conversation": {Agent: p.Agent, Channel: uuid.NewV7(), Thread: p.Thread, Message: p.Message},
		"another agent":        {Agent: uuid.NewV7(), Channel: p.Channel, Thread: p.Thread, Message: p.Message},
	} {
		if got, ok, err := s.StepCallAnswered(t.Context(), other); err != nil || ok {
			t.Errorf("%s answers %+v, %v", name, got, err)
		}
	}
	got, ok, err := s.StepCallAnswered(t.Context(), p)
	if err != nil || !ok || got.ID != call.ID {
		t.Fatalf("the answer: %+v, %t, %v", got, ok, err)
	}
	if err := s.AnswerStepCall(t.Context(), call.ID, p.Message); err != nil {
		t.Fatal(err)
	}
	got, ok, err = s.StepCallAnswered(t.Context(), p)
	if err != nil || !ok || got.Outcome != invocations.OutcomeAnswered || got.ReplyID != p.Message {
		t.Errorf("its event once more: %+v, %t, %v", got, ok, err)
	}
	p.Message = uuid.NewV7()
	if got, ok, err := s.StepCallAnswered(t.Context(), p); err != nil || ok {
		t.Errorf("a second message answers %+v, %v", got, err)
	}
}

// Ending a step's call ends its read handle, and a late answer finds no
// open call.
func TestAnEndedStepCallIsClosedForGood(t *testing.T) {
	s, store, call, _ := asked(t, false, time.Hour)
	was, err := s.EndStepCall(t.Context(), call.MessageID, invocations.OutcomeTimedOut)
	if err != nil || !was {
		t.Fatalf("ended %t, %v", was, err)
	}
	got, _, err := s.StepCall(t.Context(), call.AgentID, call.MessageID)
	if err != nil || got.Outcome != invocations.OutcomeTimedOut {
		t.Errorf("the call %+v, %v", got, err)
	}
	h, _, err := store.HandleOf(t.Context(), call.ID)
	if err != nil || h.EndedAt.IsZero() {
		t.Errorf("its handle %+v, %v", h, err)
	}
	if was, err := s.EndStepCall(t.Context(), call.MessageID, invocations.OutcomeStopped); err != nil || was {
		t.Errorf("ended twice: %t, %v", was, err)
	}
}

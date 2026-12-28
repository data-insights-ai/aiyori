// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"errors"
	"slices"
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
	if !member { // a member is asked without the opt-in to envelopes
		e := invocations.Envelope{AgentID: in.AgentID, Version: invocations.EnvelopeVersion, OptedInBy: in.AskerID, OptedInAt: now}
		if err := store.OptIn(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	s := invocations.NewService(invocations.Ports{
		Store: store, People: w.people, Agents: w.agents, Webhooks: w.webhooks, Now: func() time.Time { return now },
	})
	in.CallID = uuid.NewV7()
	in.Asked, in.Member, in.Until = chat.AskedByWorkflow, member, now.Add(wait)
	got, err := invocations.NewChat(s, func(string) bool { return true }).Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Fatalf("invoked %+v, %v", got, err)
	}
	call, ok, err := s.StepCall(t.Context(), in.CallID)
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
		got, _, err := s.StepCall(t.Context(), call.ID)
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
	if ok, err := s.AnswerStepCall(t.Context(), call.ID, p.Message); err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, ok, err = s.StepCallAnswered(t.Context(), p)
	if err != nil || !ok || got.Outcome != invocations.OutcomeAnswered || got.Answer() != p.Message {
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
	was, err := s.EndStepCall(t.Context(), call.ID, invocations.OutcomeTimedOut)
	if err != nil || !was {
		t.Fatalf("ended %t, %v", was, err)
	}
	got, _, err := s.StepCall(t.Context(), call.ID)
	if err != nil || got.Outcome != invocations.OutcomeTimedOut {
		t.Errorf("the call %+v, %v", got, err)
	}
	h, _, err := store.HandleOf(t.Context(), call.ID)
	if err != nil || h.EndedAt.IsZero() {
		t.Errorf("its handle %+v, %v", h, err)
	}
	if was, err := s.EndStepCall(t.Context(), call.ID, invocations.OutcomeStopped); err != nil || !was {
		t.Errorf("ended twice: %t, %v", was, err)
	}
	got, _, err = s.StepCall(t.Context(), call.ID)
	if err != nil || got.Outcome != invocations.OutcomeTimedOut {
		t.Errorf("ended twice the call is %+v, %v", got, err)
	}
	if was, err := s.EndStepCall(t.Context(), uuid.NewV7(), invocations.OutcomeStopped); err != nil || was {
		t.Errorf("no step's call: %t, %v", was, err)
	}
}

// A second step asks a member nowhere its answer could be the first one's:
// not in the thread that holds an open question or one given up, and not
// at the top of a direct conversation while a question is open there. At
// the top of a channel, and once the first is answered, it asks.
func TestAStepAsksWhereItsAnswerIsItsOwn(t *testing.T) {
	root := uuid.NewV7()
	for name, c := range map[string]struct {
		kind          chat.Kind
		first, second uuid.UUID
		outcome       invocations.Outcome
		busy          bool
	}{
		"one thread":                    {chat.KindPrivate, root, root, "", true},
		"a thread with one timed out":   {chat.KindPrivate, root, root, invocations.OutcomeTimedOut, true},
		"a thread with one stopped":     {chat.KindPrivate, root, root, invocations.OutcomeStopped, true},
		"a thread with one unreachable": {chat.KindPrivate, root, root, invocations.OutcomeAgentUnreachable, false},
		"a thread with one answered":    {chat.KindPrivate, root, root, invocations.OutcomeAnswered, false},
		"another thread":                {chat.KindPrivate, root, uuid.NewV7(), "", false},
		"the top of a channel":          {chat.KindPrivate, uuid.UUID{}, uuid.UUID{}, "", false},
		"the top of a direct one":       {chat.KindDirect, uuid.UUID{}, uuid.UUID{}, "", true},
		"it is free again":              {chat.KindDirect, uuid.UUID{}, uuid.UUID{}, invocations.OutcomeTimedOut, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, in := external(t, invocations.Nobody, true, c.kind)
			port, store := opted(t, w, in, true)
			in.Asked, in.Member, in.CallID, in.Message.ThreadRootID = chat.AskedByWorkflow, true, uuid.NewV7(), c.first
			if _, err := port.Invoke(t.Context(), in); err != nil {
				t.Fatal(err)
			}
			if c.outcome != "" {
				if _, err := store.CloseInvocation(t.Context(), in.CallID, c.outcome, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			in.CallID, in.Message.ID, in.ReplyID, in.Message.ThreadRootID = uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), c.second
			_, err := port.Invoke(t.Context(), in)
			if errors.Is(err, chat.ErrAgentBusy) != c.busy || !c.busy && err != nil {
				t.Errorf("the second question: %v; want it refused: %t", err, c.busy)
			}
			// The rules' locks are another message's to wait for: holding one
			// here could close a circle.
			if locks := store.StepLocks(); !slices.Equal(locks, []uuid.UUID{in.AgentID, in.AgentID}) || len(store.Locks()) != 0 {
				t.Errorf("decided behind %v and the rules' %+v; want the agent's steps alone, each time", locks, store.Locks())
			}
		})
	}
}

// answersNoOther: another agent, conversation or id names no call, whether
// this one is open or answered.
func answersNoOther(t *testing.T, port invocations.Chat, call invocations.Invocation) {
	t.Helper()
	for name, c := range map[string][3]uuid.UUID{
		"another agent":        {uuid.NewV7(), call.ChannelID, call.ReplyID},
		"another conversation": {call.AgentID, uuid.NewV7(), call.ReplyID},
		"another id":           {call.AgentID, call.ChannelID, uuid.NewV7()},
	} {
		if by, err := port.AnsweredAs(t.Context(), c[0], c[1], c[2], uuid.NewV7()); !errors.Is(err, chat.ErrNoCall) {
			t.Errorf("%s, the call %q: %v, %v", name, call.Outcome, by, err)
		}
	}
}

// Named by its reply id a call takes its answer from anywhere in the
// conversation, also of an agent that became a member since, and once.
func TestAnAnswerThatNamesItsCallClosesIt(t *testing.T) {
	for _, member := range []bool{true, false} {
		s, store, call, now := asked(t, member, time.Hour)
		*now = now.Add(time.Minute)
		port := invocations.NewChat(s, func(string) bool { return true })
		message := uuid.NewV7()
		answersNoOther(t, port, call)
		// Heard before it closed, a message under the reply's id is the answer.
		open, ok, err := s.StepCallAnswered(t.Context(), invocations.Posted{Agent: call.AgentID, Channel: call.ChannelID, Message: call.ReplyID})
		if err != nil || !ok || open.ID != call.ID {
			t.Errorf("under the reply's id: %+v, %t, %v", open, ok, err)
		}
		by, err := port.AnsweredAs(t.Context(), call.AgentID, call.ChannelID, call.ReplyID, message)
		if err != nil || by != message {
			t.Fatalf("answered by %v, %v; want %v", by, err, message)
		}
		answersNoOther(t, port, call)
		got, ok, err := s.StepCallAnswered(t.Context(), invocations.Posted{Agent: call.AgentID, Channel: call.ChannelID, Message: message})
		if err != nil || !ok || got.ID != call.ID || got.Outcome != invocations.OutcomeAnswered {
			t.Errorf("member %t: %+v, %t, %v", member, got, ok, err)
		}
		if h, had, err := store.HandleOf(t.Context(), call.ID); err != nil || had && h.EndedAt.IsZero() {
			t.Errorf("its handle %+v, %v", h, err)
		}
		// Sent again, it is still the first: the agent's retry.
		by, err = port.AnsweredAs(t.Context(), call.AgentID, call.ChannelID, call.ReplyID, uuid.NewV7())
		if err != nil || by != message {
			t.Errorf("a second answer: by %v, %v; want the first, %v", by, err, message)
		}
	}
}

// A call that ended without an answer takes none under its reply either.
func TestAnEndedCallTakesNoNamedAnswer(t *testing.T) {
	s, _, call, _ := asked(t, true, time.Hour)
	if _, err := s.EndStepCall(t.Context(), call.ID, invocations.OutcomeTimedOut); err != nil {
		t.Fatal(err)
	}
	port := invocations.NewChat(s, func(string) bool { return true })
	by, err := port.AnsweredAs(t.Context(), call.AgentID, call.ChannelID, call.ReplyID, uuid.NewV7())
	if !errors.Is(err, chat.ErrNoCall) {
		t.Errorf("answered by %v, %v", by, err)
	}
}

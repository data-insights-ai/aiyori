// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// invokedExternal is an external agent's admitted call without
// membership through the chat port, with the service behind it and a
// clock the test moves.
func invokedExternal(t *testing.T) (*invocations.Service, *invocationstest.Store, invocations.Invocation, *time.Time) {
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
	got, err := invocations.NewChat(s, func(string) bool { return true }).Invoke(t.Context(), in)
	if err != nil || !got.Admitted() {
		t.Fatalf("invoked %+v, %v", got, err)
	}
	logged := store.Invocations()
	return s, store, logged[len(logged)-1], &now
}

// The read handle exists from the call's start and ends 15 minutes after
// it, however late the envelope goes out.
func TestTheReadHandleStartsWithTheCall(t *testing.T) {
	s, store, inv, now := invokedExternal(t)
	h, ok, err := store.HandleOf(t.Context(), inv.ID)
	if err != nil || !ok || !h.ExpiresAt.Equal(inv.CreatedAt.Add(invocations.HandleLifetime)) {
		t.Fatalf("the handle at the call's start %+v, %v, %v", h, ok, err)
	}
	*now = now.Add(10 * time.Minute)
	handed, ok, err := s.Hand(t.Context(), inv.ID)
	if err != nil || !ok || !handed.ExpiresAt.Equal(inv.CreatedAt.Add(invocations.HandleLifetime)) {
		t.Errorf("a late envelope %+v, %v, %v", handed, ok, err)
	}
	*now = now.Add(10 * time.Minute)
	if _, _, err := s.Hand(t.Context(), inv.ID); err == nil {
		t.Error("an envelope past the handle's end")
	}
}

// Every event that ends handles, coming before the envelope went out,
// ends the call's handle and closes the call at once: no envelope hands
// one out, and the call closes as agentUnreachable when the agent can no
// longer be reached, as stopped otherwise.
func TestAnEndingBeforeTheEnvelopeEndsTheCall(t *testing.T) {
	for _, reason := range []invocations.EndReason{
		invocations.EndRuntimeNone, invocations.EndIntegrationsOff, invocations.EndWorkspaceOff, invocations.EndAgentDisabled,
		invocations.EndMentionDeleted, invocations.EndConsentWithdrawn, invocations.EndAskerLeft, invocations.EndConversationOff,
	} {
		t.Run(string(reason), func(t *testing.T) {
			s, store, inv, _ := invokedExternal(t)
			e := invocations.HandleEvent{
				Reason: reason, Message: inv.MessageID, Agent: inv.AgentID, Channel: inv.ChannelID, Asker: inv.AskerID,
			}
			n, err := s.End(t.Context(), e)
			if err != nil || n != 1 {
				t.Fatalf("ended %d, %v", n, err)
			}
			if handed, _, err := s.Hand(t.Context(), inv.ID); err == nil || handed.Token != "" {
				t.Errorf("handed out %+v, %v", handed, err)
			}
			want := invocations.OutcomeStopped
			if reason == invocations.EndRuntimeNone || reason == invocations.EndIntegrationsOff {
				want = invocations.OutcomeAgentUnreachable
			}
			got, _ := store.Invocation(t.Context(), inv.ID)
			if got.Outcome != want {
				t.Errorf("closed as %q", got.Outcome)
			}
		})
	}
}

// An agent whose runtime turns none has its open calls closed as
// agentUnreachable and their handles ended, before any envelope.
func TestAnAgentThatTurnsNoneIsUnreachable(t *testing.T) {
	s, store, inv, _ := invokedExternal(t)
	if err := s.Unreachable(t.Context(), inv.AgentID); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Invocation(t.Context(), inv.ID)
	h, _, _ := store.HandleOf(t.Context(), inv.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable || h.EndReason != invocations.EndRuntimeNone {
		t.Errorf("closed as %q, handle %+v", got.Outcome, h)
	}
	if _, _, err := s.Hand(t.Context(), inv.ID); err == nil {
		t.Error("an envelope of an unreachable agent")
	}
}

// While integrations is switched off the sweep ends every external
// handle and the open call closes as agentUnreachable; switched on, a live call
// stays open. A call without a handle never gets one from an envelope.
func TestTheSweepEndsHandlesWhileIntegrationsIsOff(t *testing.T) {
	s, store, inv, _ := invokedExternal(t)
	if err := s.Sweep(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Invocation(t.Context(), inv.ID); got.Outcome != "" {
		t.Fatalf("a live call closed as %q", got.Outcome)
	}
	if err := s.Sweep(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Invocation(t.Context(), inv.ID)
	h, _, _ := store.HandleOf(t.Context(), inv.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable || h.EndReason != invocations.EndIntegrationsOff {
		t.Errorf("integrations off: %q, handle %+v", got.Outcome, h)
	}
	bare := inv
	bare.ID, bare.Outcome, bare.ClosedAt = uuid.NewV7(), "", time.Time{}
	if err := store.OpenInvocation(t.Context(), bare); err != nil {
		t.Fatal(err)
	}
	if handed, _, err := s.Hand(t.Context(), bare.ID); err == nil || handed.Token != "" {
		t.Errorf("a call without a handle got one: %+v, %v", handed, err)
	}
}

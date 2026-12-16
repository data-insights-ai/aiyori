// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// clock is a time the test moves.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type handled struct {
	s     *invocations.Service
	store *invocationstest.Store
	clock *clock
}

func handling(t *testing.T) handled {
	t.Helper()
	c := &clock{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	store := invocationstest.NewStore()
	return handled{s: invocations.NewService(invocations.Ports{Store: store, Now: c.Now}), store: store, clock: c}
}

// external opens an external invocation and issues its handle.
func (h handled) external(t *testing.T) (invocations.Invocation, string) {
	t.Helper()
	inv := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: uuid.NewV7(), AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: h.clock.now,
	}
	err := h.store.OpenInvocation(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := h.s.Issue(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv, token
}

func (h handled) read(t *testing.T, inv invocations.Invocation, token string) error {
	t.Helper()
	got, err := h.s.Read(t.Context(), token, invocations.HandleCall{Account: inv.AgentID, Live: true})
	if err == nil && got.ID != inv.ID {
		t.Errorf("reads %+v for %+v", got, inv)
	}
	return err
}

// A handle reads for 15 minutes from its issue and not a moment longer.
func TestAHandleEndsAfterFifteenMinutes(t *testing.T) {
	h := handling(t)
	inv, token := h.external(t)
	h.clock.now = h.clock.now.Add(invocations.HandleLifetime - time.Nanosecond)
	err := h.read(t, inv, token)
	if err != nil {
		t.Fatalf("before its end: %v", err)
	}
	h.clock.now = h.clock.now.Add(time.Nanosecond)
	err = h.read(t, inv, token)
	if !errors.Is(err, invocations.ErrHandleExpired) {
		t.Errorf("at its end: %v", err)
	}
}

// A handle reads only with a live credential of its agent and never
// together with Aiyori-Owner-Access; a token that is none reads nothing.
func TestAHandleNeedsItsAgentsLiveCredentialAlone(t *testing.T) {
	h := handling(t)
	inv, token := h.external(t)
	for _, tc := range []struct {
		name string
		call invocations.HandleCall
		want error
	}{
		{"with the owner's handle", invocations.HandleCall{Account: inv.AgentID, Live: true, OwnerAccess: true}, invocations.ErrWithOwnerAccess},
		{"a revoked key", invocations.HandleCall{Account: inv.AgentID}, invocations.ErrNoCredential},
		{"another agent's key", invocations.HandleCall{Account: uuid.NewV7(), Live: true}, invocations.ErrNoCredential},
	} {
		_, err := h.s.Read(t.Context(), token, tc.call)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	_, err := h.s.Read(t.Context(), token+"x", invocations.HandleCall{Account: inv.AgentID, Live: true})
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("another token: %v", err)
	}
}

// Only an open external invocation gets a handle.
func TestOnlyAnOpenExternalInvocationGetsAHandle(t *testing.T) {
	h := handling(t)
	for _, inv := range []invocations.Invocation{
		{ID: uuid.NewV7(), Runtime: invocations.RuntimeHosted},
		{ID: uuid.NewV7(), Runtime: invocations.RuntimeNone},
		{ID: uuid.NewV7(), Runtime: invocations.RuntimeExternal, Outcome: invocations.OutcomeAnswered},
	} {
		_, _, err := h.s.Issue(t.Context(), inv)
		if !errors.Is(err, invocations.ErrNotExternal) {
			t.Errorf("%+v: %v", inv, err)
		}
	}
}

// Closing or stopping the reply closes the invocation and ends its
// handle at once.
func TestClosingTheReplyEndsItsHandle(t *testing.T) {
	for _, outcome := range []invocations.Outcome{invocations.OutcomeAnswered, invocations.OutcomeStopped, invocations.OutcomeAgentUnreachable} {
		h := handling(t)
		inv, token := h.external(t)
		err := h.s.Close(t.Context(), inv.ID, outcome)
		if err != nil {
			t.Fatal(err)
		}
		err = h.read(t, inv, token)
		if !errors.Is(err, invocations.ErrHandleEnded) {
			t.Errorf("%s: %v", outcome, err)
		}
		asked, err := h.store.AskedBy(t.Context(), inv.AskerID)
		if err != nil || asked[0].Outcome != outcome {
			t.Errorf("%s: closed as %+v, %v", outcome, asked, err)
		}
	}
	h := handling(t)
	inv, _ := h.external(t)
	err := h.s.Close(t.Context(), inv.ID, "")
	if err == nil {
		t.Error("closed without an outcome")
	}
}

// Every event ADR 0040 lists ends the handles it is about at once, and
// leaves others reading.
func TestEveryEventEndsItsHandles(t *testing.T) {
	for _, tc := range []struct {
		event  string
		reason invocations.EndReason
		of     func(invocations.Invocation) invocations.HandleEvent
	}{
		{"the reply closes", invocations.EndReplyClosed, byInvocation},
		{"the reply is stopped", invocations.EndReplyStopped, byInvocation},
		{"the asker is disabled", invocations.EndAskerDisabled, byAsker},
		{"the asker is erased", invocations.EndAskerErased, byAsker},
		{"the asker loses the conversation", invocations.EndAskerLeft, byAskerHere},
		{"the mention is deleted", invocations.EndMentionDeleted, byMessage},
		{"the mention is edited", invocations.EndMentionEdited, byMessage},
		{"the conversation's policy turns off", invocations.EndPolicyOff, byAgentHere},
		{"a member withdraws their yes", invocations.EndConsentWithdrawn, byAgentHere},
		{"the conversation's switch turns off", invocations.EndConversationOff, byChannel},
		{"the workspace's switch turns off", invocations.EndWorkspaceOff, everyOne},
		{"the agent is disabled", invocations.EndAgentDisabled, byAgent},
		{"one of its keys or grants is revoked", invocations.EndAccessRevoked, byAgent},
		{"the agent's owner changes", invocations.EndOwnerChanged, byAgent},
		{"a person's external agent's owner loses the conversation", invocations.EndOwnerLeft, byAgentHere},
		{"integrations is switched off", invocations.EndIntegrationsOff, everyOne},
		{"the runtime changes to none", invocations.EndRuntimeNone, byAgent},
	} {
		t.Run(tc.event, func(t *testing.T) { endsItsHandles(t, tc.reason, tc.of) })
	}
}

// endsItsHandles ends by the event of reason scoped by of an
// invocation's handle, and another's only when it ends every one.
func endsItsHandles(t *testing.T, reason invocations.EndReason, of func(invocations.Invocation) invocations.HandleEvent) {
	h := handling(t)
	inv, token := h.external(t)
	other, otherToken := h.external(t)
	e := of(inv)
	e.Reason = reason
	all := e == invocations.HandleEvent{Reason: reason}
	n, err := h.s.End(t.Context(), e)
	want := map[bool]int{false: 1, true: 2}[all]
	if err != nil || n != want {
		t.Fatalf("ended %d, %v", n, err)
	}
	err = h.read(t, inv, token)
	if !errors.Is(err, invocations.ErrHandleEnded) {
		t.Errorf("its handle: %v", err)
	}
	err = h.read(t, other, otherToken)
	if all != errors.Is(err, invocations.ErrHandleEnded) || (!all && err != nil) {
		t.Errorf("another invocation's handle: %v", err)
	}
	got, err := h.store.Invocation(t.Context(), inv.ID)
	if err != nil || got.Outcome == "" || got.ClosedAt.IsZero() {
		t.Errorf("its call stays open: %+v, %v", got, err)
	}
	got, err = h.store.Invocation(t.Context(), other.ID)
	if err != nil || all == (got.Outcome == "") {
		t.Errorf("another call is %q", got.Outcome)
	}
}

// The scopes of the events.

func byInvocation(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Invocation: i.ID}
}

func byMessage(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Message: i.MessageID}
}

func byAsker(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Asker: i.AskerID}
}

func byAskerHere(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Asker: i.AskerID, Channel: i.ChannelID}
}

func byAgent(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Agent: i.AgentID}
}

func byAgentHere(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Agent: i.AgentID, Channel: i.ChannelID}
}

func byChannel(i invocations.Invocation) invocations.HandleEvent {
	return invocations.HandleEvent{Channel: i.ChannelID}
}

func everyOne(invocations.Invocation) invocations.HandleEvent { return invocations.HandleEvent{} }

// An event without the ids it is scoped by ends nothing rather than
// more.
func TestAnEventWithoutItsIDsEndsNothing(t *testing.T) {
	h := handling(t)
	inv, token := h.external(t)
	_, err := h.s.End(t.Context(), invocations.HandleEvent{Reason: invocations.EndPolicyOff, Agent: inv.AgentID})
	if err == nil {
		t.Error("ended without the channel")
	}
	err = h.read(t, inv, token)
	if err != nil {
		t.Errorf("the handle: %v", err)
	}
}

// An agent's message is as deep as its deepest open invocation in the
// conversation and at least 1; a person's is 0.
func TestAMessagesDepthFollowsItsAgentsOpenInvocations(t *testing.T) {
	h := handling(t)
	inv, _ := h.external(t)
	deeper := inv
	deeper.ID, deeper.Hops = uuid.NewV7(), 2
	err := h.store.OpenInvocation(t.Context(), deeper)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		author  uuid.UUID
		byAgent bool
		channel uuid.UUID
		want    int
	}{
		{"the agent's here", inv.AgentID, true, inv.ChannelID, 2},
		{"the agent's elsewhere", inv.AgentID, true, uuid.NewV7(), 1},
		{"a person's", inv.AskerID, false, inv.ChannelID, 0},
	} {
		got, err := h.s.MessageDepth(t.Context(), tc.author, tc.byAgent, tc.channel)
		if err != nil || got != tc.want {
			t.Errorf("%s: %d, %v", tc.name, got, err)
		}
	}
	err = h.s.Close(t.Context(), deeper.ID, invocations.OutcomeAnswered)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.s.MessageDepth(t.Context(), inv.AgentID, true, inv.ChannelID)
	if err != nil || got != 1 {
		t.Errorf("after closing the deeper one: %d, %v", got, err)
	}
}

// A stopped reply ends the handle as stopped, a closed one as closed.
func TestTheHandleEndsForWhyTheReplyClosed(t *testing.T) {
	for outcome, want := range map[invocations.Outcome]invocations.EndReason{
		invocations.OutcomeStopped: invocations.EndReplyStopped, invocations.OutcomeAnswered: invocations.EndReplyClosed,
	} {
		h := handling(t)
		inv, token := h.external(t)
		err := h.s.Close(t.Context(), inv.ID, outcome)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := h.store.HandleByHash(t.Context(), handles.Hash(token))
		if err != nil || got.EndReason != want || !got.EndedAt.Equal(h.clock.now) {
			t.Errorf("%s: %+v, %v", outcome, got, err)
		}
	}
}

// A handle never reads past its reply's close, even where nothing ended
// it.
func TestAHandleNeverReadsPastTheRepliesClose(t *testing.T) {
	h := handling(t)
	inv, token := h.external(t)
	closed, err := h.store.CloseInvocation(t.Context(), inv.ID, invocations.OutcomeFailed, h.clock.now)
	if err != nil || !closed {
		t.Fatal(closed, err)
	}
	err = h.read(t, inv, token)
	if !errors.Is(err, invocations.ErrHandleEnded) {
		t.Errorf("after the close: %v", err)
	}
}

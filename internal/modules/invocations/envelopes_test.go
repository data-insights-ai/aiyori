// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// enveloped is a service on a store with one open external invocation.
func enveloped(t *testing.T) (*invocations.Service, *invocationstest.Store, invocations.Invocation) {
	t.Helper()
	store := invocationstest.NewStore()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := invocations.NewService(invocations.Ports{Store: store, Now: func() time.Time { return now }})
	inv := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: uuid.NewV7(), AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(),
		ReplyID: uuid.NewV7(), Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: now,
	}
	if err := store.OpenInvocation(t.Context(), inv); err != nil {
		t.Fatal(err)
	}
	// As the chat port does when the call opens.
	if _, _, err := s.Issue(t.Context(), inv); err != nil {
		t.Fatal(err)
	}
	return s, store, inv
}

// An envelope hands out the invocation's read handle; a retried one a new
// token of the same handle, which keeps its end, and the old token no
// longer reads. A closed invocation gets no envelope.
func TestAnEnvelopeHandsOutTheReadHandle(t *testing.T) {
	s, _, inv := enveloped(t)
	ctx := t.Context()
	call := invocations.HandleCall{Account: inv.AgentID, Live: true}
	first, ok, err := s.Hand(ctx, inv.ID)
	if err != nil || !ok || first.Token == "" || first.ID != inv.ID || !first.ExpiresAt.Equal(inv.CreatedAt.Add(invocations.HandleLifetime)) {
		t.Fatalf("the first envelope %+v, %v, %v", first, ok, err)
	}
	again, ok, err := s.Hand(ctx, inv.ID)
	if err != nil || !ok || again.Token == first.Token || !again.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("a retried envelope %+v, %v, %v", again, ok, err)
	}
	if _, err := s.Read(ctx, first.Token, call); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("the first token after a retry: %v", err)
	}
	if got, err := s.Read(ctx, again.Token, call); err != nil || got.ID != inv.ID {
		t.Errorf("the retried token: %+v, %v", got, err)
	}
	if err := s.Close(ctx, inv.ID, invocations.OutcomeAnswered); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Hand(ctx, inv.ID); err == nil {
		t.Error("an envelope of a closed invocation")
	}
}

// A delivery to a member is logged as an invocation of trigger
// membership, read as a member, and closes with how it ended; an
// external agent's envelope that never arrived closes its invocation as
// agentUnreachable with its handle, one that did leaves it open.
func TestDeliveriesAreLoggedAndClosed(t *testing.T) {
	s, store, inv := enveloped(t)
	ctx := t.Context()
	member, account := uuid.NewV7(), uuid.NewV7()
	if err := s.Reached(ctx, member, account, inv.AskerID, inv.ChannelID, inv.MessageID); err != nil {
		t.Fatal(err)
	}
	logged, err := store.Invocation(ctx, member)
	if err != nil || !logged.Member || logged.Trigger != invocations.TriggerMembership || logged.Runtime != invocations.RuntimeNone || logged.Outcome != "" {
		t.Fatalf("the member's delivery logged %+v, %v", logged, err)
	}
	if _, ok, err := s.Hand(ctx, member); err != nil || ok {
		t.Errorf("a member's delivery handed an envelope: %v, %v", ok, err)
	}
	if err := s.Delivered(ctx, member, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Invocation(ctx, member); got.Outcome != invocations.OutcomeDelivered {
		t.Errorf("the member's delivery closed as %q", got.Outcome)
	}
	if _, _, err := s.Hand(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delivered(ctx, inv.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Invocation(ctx, inv.ID); got.Outcome != "" {
		t.Errorf("a delivered envelope closed its invocation as %q", got.Outcome)
	}
	if err := s.Delivered(ctx, inv.ID, false); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Invocation(ctx, inv.ID)
	h, _, _ := store.HandleOf(ctx, inv.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable || h.EndedAt.IsZero() {
		t.Errorf("an envelope that never arrived: %q, handle %+v", got.Outcome, h)
	}
}

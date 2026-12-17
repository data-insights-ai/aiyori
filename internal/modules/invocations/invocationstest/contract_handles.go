// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

func closing(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, channel := uuid.NewV7(), uuid.NewV7()
	first, second := invocation(agent, uuid.NewV7(), channel, 1), invocation(agent, uuid.NewV7(), channel, 2)
	elsewhere := invocation(agent, uuid.NewV7(), uuid.NewV7(), 3)
	first.Hops, second.Hops, elsewhere.Hops = 1, 3, 2
	for _, i := range []invocations.Invocation{first, second, elsewhere} {
		must(t, s.OpenInvocation(ctx, i))
	}
	openHops(t, s, agent, channel, 1, 3)
	closed, err := s.CloseInvocation(ctx, second.ID, invocations.OutcomeAgentUnreachable, at(5))
	if err != nil || !closed {
		t.Fatalf("closed %v, %v", closed, err)
	}
	again, err := s.CloseInvocation(ctx, second.ID, invocations.OutcomeAnswered, at(6))
	if err != nil || again {
		t.Errorf("closed again %v, %v", again, err)
	}
	none, err := s.CloseInvocation(ctx, uuid.NewV7(), invocations.OutcomeAnswered, at(6))
	if err != nil || none {
		t.Errorf("closed none %v, %v", none, err)
	}
	openHops(t, s, agent, channel, 1)
	asked, err := s.AskedBy(ctx, second.AskerID)
	if err != nil || len(asked) != 1 || asked[0].Outcome != invocations.OutcomeAgentUnreachable || !asked[0].ClosedAt.Equal(at(5)) {
		t.Errorf("the closed invocation reads %+v, %v", asked, err)
	}
}

// retiring closes every open invocation of one agent, in each
// conversation, and nothing of another agent or already closed.
func retiring(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, other, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	open, elsewhere := invocation(agent, uuid.NewV7(), channel, 1), invocation(agent, uuid.NewV7(), uuid.NewV7(), 2)
	done, others := invocation(agent, uuid.NewV7(), channel, 3), invocation(other, uuid.NewV7(), channel, 4)
	open.Member, open.Trigger, open.Runtime = true, invocations.TriggerOutgoingWebhook, invocations.RuntimeNone
	for _, i := range []invocations.Invocation{open, elsewhere, done, others} {
		must(t, s.OpenInvocation(ctx, i))
	}
	_, err := s.CloseInvocation(ctx, done.ID, invocations.OutcomeDelivered, at(5))
	must(t, err)
	n, err := s.CloseOpenOf(ctx, agent, invocations.OutcomeAgentUnreachable, at(6))
	if err != nil || n != 2 {
		t.Fatalf("closed %d, %v", n, err)
	}
	for id, want := range map[uuid.UUID]invocations.Outcome{
		open.ID: invocations.OutcomeAgentUnreachable, elsewhere.ID: invocations.OutcomeAgentUnreachable,
		done.ID: invocations.OutcomeDelivered, others.ID: "",
	} {
		got, err := s.Invocation(ctx, id)
		if err != nil || got.Outcome != want {
			t.Errorf("%v: %q, %v; want %q", id, got.Outcome, err, want)
		}
	}
	openHops(t, s, agent, channel)
}

func openHops(t *testing.T, s invocations.Store, agent, channel uuid.UUID, want ...int) {
	t.Helper()
	hops, err := s.OpenHops(t.Context(), agent, channel)
	slices.Sort(hops)
	if err != nil || !slices.Equal(hops, want) {
		t.Errorf("open hops %v, want %v, %v", hops, want, err)
	}
}

func handleOf(inv invocations.Invocation) invocations.Handle {
	hash := sha256.Sum256(inv.ID[:])
	return invocations.Handle{InvocationID: inv.ID, TokenHash: hash[:], ExpiresAt: inv.CreatedAt.Add(invocations.HandleLifetime)}
}

func issuing(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	inv := invocation(uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), 1)
	must(t, s.OpenInvocation(ctx, inv))
	h := handleOf(inv)
	must(t, s.IssueHandle(ctx, h))
	got, of, err := s.HandleByHash(ctx, h.TokenHash)
	if err != nil || got.InvocationID != inv.ID || !bytes.Equal(got.TokenHash, h.TokenHash) || !got.ExpiresAt.Equal(h.ExpiresAt) ||
		!got.EndedAt.IsZero() || got.EndReason != "" || of.ID != inv.ID || of.AgentID != inv.AgentID || !of.ClosedAt.IsZero() {
		t.Errorf("read back %+v of %+v, %v", got, of, err)
	}
	_, _, err = s.HandleByHash(ctx, bytes.Repeat([]byte{7}, 32))
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("an unknown hash: %v", err)
	}
	second := h
	second.TokenHash = bytes.Repeat([]byte{9}, 32)
	err = s.IssueHandle(ctx, second)
	if err == nil {
		t.Error("a second handle of one invocation")
	}
	orphan := handleOf(invocation(uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), 2))
	err = s.IssueHandle(ctx, orphan)
	if err == nil {
		t.Error("a handle of no invocation")
	}
}

// ended is what the handle of i reads back as.
func ended(t *testing.T, s invocations.Store, i invocations.Invocation) invocations.Handle {
	t.Helper()
	h, _, err := s.HandleByHash(t.Context(), handleOf(i).TokenHash)
	must(t, err)
	return h
}

// endsOnly ends the handles of scope for reason and wants n ended.
func endsOnly(t *testing.T, s invocations.Store, scope invocations.HandleScope, reason invocations.EndReason, n int) {
	t.Helper()
	got, err := s.EndHandles(t.Context(), scope, reason, at(10))
	if err != nil || got != n {
		t.Errorf("%+v ended %d, want %d, %v", scope, got, n, err)
	}
}

func ending(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, channel, asker := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	mine := invocation(agent, asker, channel, 1)
	sameAgentElsewhere := invocation(agent, asker, uuid.NewV7(), 2)
	otherAgentHere := invocation(uuid.NewV7(), uuid.NewV7(), channel, 3)
	for _, i := range []invocations.Invocation{mine, sameAgentElsewhere, otherAgentHere} {
		must(t, s.OpenInvocation(ctx, i))
		must(t, s.IssueHandle(ctx, handleOf(i)))
	}
	endsOnly(t, s, invocations.HandleScope{}, invocations.EndWorkspaceOff, 0)
	endsOnly(t, s, invocations.HandleScope{Agent: agent, Channel: channel}, invocations.EndPolicyOff, 1)
	if h := ended(t, s, mine); h.EndReason != invocations.EndPolicyOff || !h.EndedAt.Equal(at(10)) {
		t.Errorf("its handle %+v", h)
	}
	for _, scope := range []invocations.HandleScope{
		{Invocation: mine.ID}, {Message: mine.MessageID}, {Asker: uuid.NewV7()}, {Agent: uuid.NewV7()}, {Channel: uuid.NewV7()},
	} {
		endsOnly(t, s, scope, invocations.EndMentionEdited, 0)
	}
	endsOnly(t, s, invocations.HandleScope{Message: otherAgentHere.MessageID}, invocations.EndMentionDeleted, 1)
	endsOnly(t, s, invocations.HandleScope{Every: true}, invocations.EndIntegrationsOff, 1)
	for i, want := range map[invocations.Invocation]invocations.EndReason{
		mine: invocations.EndPolicyOff, otherAgentHere: invocations.EndMentionDeleted, sameAgentElsewhere: invocations.EndIntegrationsOff,
	} {
		if got := ended(t, s, i).EndReason; got != want {
			t.Errorf("%s ended for %s, want %s", i.ID, got, want)
		}
	}
}

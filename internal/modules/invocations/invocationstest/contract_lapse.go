// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// lapsing: an external call without membership closes as timedOut once
// its handle ended or expired, not before, and never a member's, a
// hosted one's or one without a handle; an agent's open external calls
// close with an outcome, another agent's stay open until every one's do.
func lapsing(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, other := uuid.NewV7(), uuid.NewV7()
	ended, expired, live := invocation(agent, uuid.NewV7(), uuid.NewV7(), 1), invocation(agent, uuid.NewV7(), uuid.NewV7(), 1),
		invocation(agent, uuid.NewV7(), uuid.NewV7(), 30)
	member, hosted, bare := live, live, invocation(other, uuid.NewV7(), uuid.NewV7(), 1)
	member.ID, member.Member = uuid.NewV7(), true
	hosted.ID, hosted.Runtime = uuid.NewV7(), invocations.RuntimeHosted
	for _, i := range []invocations.Invocation{ended, expired, live, member, hosted, bare} {
		must(t, s.OpenInvocation(ctx, i))
	}
	for _, i := range []invocations.Invocation{ended, expired, live, member, hosted} {
		must(t, s.IssueHandle(ctx, handleOf(i)))
	}
	_, err := s.EndHandles(ctx, invocations.HandleScope{Invocation: ended.ID}, invocations.EndMentionEdited, at(2))
	must(t, err)
	closed, err := s.CloseLapsed(ctx, at(20))
	must(t, err)
	for _, want := range []struct {
		i      invocations.Invocation
		closed bool
	}{{ended, true}, {expired, true}, {live, false}, {member, false}, {hosted, false}, {bare, false}} {
		got, err := s.Invocation(ctx, want.i.ID)
		must(t, err)
		if slices.Contains(closed, want.i.ID) != want.closed || (got.Outcome == invocations.OutcomeTimedOut) != want.closed {
			t.Errorf("lapsed %v (%q), want %v: %+v", slices.Contains(closed, want.i.ID), got.Outcome, want.closed, want.i)
		}
	}
	none, err := s.CloseOpenExternal(ctx, invocations.HandleScope{}, invocations.OutcomeAgentUnreachable, at(21))
	must(t, err)
	if len(none) != 0 {
		t.Errorf("an empty scope closed %v", none)
	}
	gone, err := s.CloseOpenExternal(ctx, invocations.HandleScope{Agent: agent}, invocations.OutcomeAgentUnreachable, at(21))
	must(t, err)
	if !slices.Equal(gone, []uuid.UUID{live.ID}) {
		t.Errorf("the agent's open external calls closed %v, want %v", gone, live.ID)
	}
	if got, _ := s.Invocation(ctx, bare.ID); got.Outcome != "" {
		t.Errorf("another agent's call closed as %q", got.Outcome)
	}
	every, err := s.CloseOpenExternal(ctx, invocations.HandleScope{Every: true}, invocations.OutcomeAgentUnreachable, at(22))
	must(t, err)
	if !slices.Contains(every, bare.ID) || slices.Contains(every, member.ID) || slices.Contains(every, hosted.ID) {
		t.Errorf("every agent's open external calls closed %v", every)
	}
}

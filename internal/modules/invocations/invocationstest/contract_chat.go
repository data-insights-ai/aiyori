// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

func chatting(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, channel := uuid.NewV7(), uuid.NewV7()
	visit := invocation(agent, uuid.NewV7(), channel, 1)
	visit.ReplyID, visit.ThreadRootID = uuid.NewV7(), uuid.NewV7()
	member := invocation(agent, uuid.NewV7(), channel, 2)
	member.ReplyID, member.Member = uuid.NewV7(), true
	elsewhere := invocation(agent, uuid.NewV7(), uuid.NewV7(), 3)
	for _, i := range []invocations.Invocation{visit, member, elsewhere} {
		must(t, s.OpenInvocation(ctx, i))
	}
	open, err := s.OpenWithoutMembership(ctx, agent, channel)
	if err != nil || len(open) != 1 || open[0].ID != visit.ID || open[0].ThreadRootID != visit.ThreadRootID || open[0].Member {
		t.Fatalf("open without membership %+v, %v", open, err)
	}
	closingByReply(t, s, visit)
	if open, err := s.OpenWithoutMembership(ctx, agent, channel); err != nil || len(open) != 0 {
		t.Errorf("open after its close %+v, %v", open, err)
	}
	if hops, err := s.OpenHops(ctx, agent, channel); err != nil || len(hops) != 1 {
		t.Errorf("the member's call stays open: %v, %v", hops, err)
	}
}

// closingByReply closes visit by its reply, once.
func closingByReply(t *testing.T, s invocations.Store, visit invocations.Invocation) {
	ctx := t.Context()
	id, ok, err := s.CloseInvocationOfReply(ctx, visit.ReplyID, invocations.OutcomeAnswered, at(4))
	if err != nil || !ok || id != visit.ID {
		t.Fatalf("closed %v %v, %v", id, ok, err)
	}
	if _, ok, err := s.CloseInvocationOfReply(ctx, visit.ReplyID, invocations.OutcomeFailed, at(5)); err != nil || ok {
		t.Errorf("closed twice: %v, %v", ok, err)
	}
	if _, ok, err := s.CloseInvocationOfReply(ctx, uuid.NewV7(), invocations.OutcomeFailed, at(5)); err != nil || ok {
		t.Errorf("closed a reply of none: %v, %v", ok, err)
	}
}

func rules(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	channel, agent := uuid.NewV7(), uuid.NewV7()
	r, err := s.Rules(ctx, channel, agent)
	if err != nil || r.Workspace || r.SwitchedOff || r.Policy != nil {
		t.Fatalf("a new workspace's rules %+v, %v", r, err)
	}
	thread := invocations.Grant{Reach: invocations.ReachThread}
	must(t, s.SetPolicy(ctx, invocations.Policy{ChannelID: channel, AgentID: agent, Grant: thread, SetBy: uuid.NewV7(), SetAt: at(1)}))
	must(t, s.SwitchOff(ctx, invocations.Switch{ChannelID: channel, OffBy: uuid.NewV7(), OffAt: at(2)}))
	r, err = s.Rules(ctx, channel, agent)
	if err != nil || !r.SwitchedOff || r.Policy == nil || *r.Policy != thread {
		t.Errorf("the channel's rules %+v, %v", r, err)
	}
	if other, err := s.Rules(ctx, uuid.NewV7(), agent); err != nil || other.SwitchedOff || other.Policy != nil {
		t.Errorf("another channel's %+v, %v", other, err)
	}
}

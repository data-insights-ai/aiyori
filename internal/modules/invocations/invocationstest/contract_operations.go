// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// operating: the operations' writes are idempotent and read back: the
// workspace's switch, a conversation's switch with its first switcher, a
// policy replaced and removed, a yes kept once and withdrawn but not one a
// hold keeps erased, a notice and an opt-in replaced, an opt-out.
func operating(t *testing.T, s invocations.Store) {
	channel, agent, ada, bob := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	switching(t, s, channel, ada, bob)
	policing(t, s, channel, agent, ada, bob)
	consenting(t, s, channel, agent, ada, bob)
	noticing(t, s, agent, ada, bob)
	opting(t, s, agent, ada, bob)
}

func switching(t *testing.T, s invocations.Store, channel, ada, bob uuid.UUID) {
	ctx := t.Context()
	must(t, s.SetWorkspace(ctx, true, at(1)))
	on, err := s.Workspace(ctx)
	must(t, err)
	must(t, s.SetWorkspace(ctx, false, at(2)))
	off, err := s.Workspace(ctx)
	must(t, err)
	if !on || off {
		t.Errorf("the workspace's switch read %v, then %v", on, off)
	}
	must(t, s.TurnOff(ctx, invocations.Switch{ChannelID: channel, OffBy: ada, OffAt: at(1)}))
	must(t, s.TurnOff(ctx, invocations.Switch{ChannelID: channel, OffBy: bob, OffAt: at(2)}))
	switched, err := s.SwitchesOffBy(ctx, ada)
	must(t, err)
	isOff, err := s.SwitchedOff(ctx, channel)
	must(t, err)
	if !isOff || len(switched) != 1 {
		t.Errorf("off %v, ada's switches %+v", isOff, switched)
	}
	turned, err := s.TurnOn(ctx, channel)
	must(t, err)
	again, err := s.TurnOn(ctx, channel)
	must(t, err)
	isOff, err = s.SwitchedOff(ctx, channel)
	must(t, err)
	if !turned || again || isOff {
		t.Errorf("turned on %v, again %v, off %v", turned, again, isOff)
	}
}

func policing(t *testing.T, s invocations.Store, channel, agent, ada, bob uuid.UUID) {
	ctx := t.Context()
	thread := invocations.Grant{Reach: invocations.ReachThread, Documents: true}
	ids := invocations.Grant{Reach: invocations.ReachIDs}
	must(t, s.PutPolicy(ctx, invocations.Policy{ChannelID: channel, AgentID: agent, Grant: ids, SetBy: ada, SetAt: at(1)}))
	must(t, s.PutPolicy(ctx, invocations.Policy{ChannelID: channel, AgentID: agent, Grant: thread, SetBy: bob, SetAt: at(2)}))
	policies, err := s.PoliciesIn(ctx, channel)
	must(t, err)
	if len(policies) != 1 || policies[0].Grant != thread || policies[0].SetBy != bob || !policies[0].SetAt.Equal(at(2)) {
		t.Errorf("policies %+v", policies)
	}
	removed, err := s.RemovePolicy(ctx, channel, agent)
	must(t, err)
	twice, err := s.RemovePolicy(ctx, channel, agent)
	must(t, err)
	if !removed || twice {
		t.Errorf("removed %v, twice %v", removed, twice)
	}
}

func consenting(t *testing.T, s invocations.Store, channel, agent, ada, bob uuid.UUID) {
	ctx := t.Context()
	must(t, s.GiveYes(ctx, invocations.Consent{ChannelID: channel, AgentID: agent, MemberID: ada, SaidAt: at(1)}))
	must(t, s.GiveYes(ctx, invocations.Consent{ChannelID: channel, AgentID: agent, MemberID: ada, SaidAt: at(2)}))
	must(t, s.GiveYes(ctx, invocations.Consent{ChannelID: channel, AgentID: agent, MemberID: bob, SaidAt: at(3)}))
	must(t, s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		must(t, tx.LockHolds(ctx))
		return tx.EraseConsents(ctx, []uuid.UUID{bob}, records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{}}, at(4))
	}))
	consents, err := s.ConsentsIn(ctx, channel)
	must(t, err)
	if len(consents) != 2 || !consents[0].SaidAt.Equal(at(1)) || consents[1].ErasedAt.IsZero() {
		t.Errorf("consents %+v", consents)
	}
	withdrawn, err := s.Withdraw(ctx, channel, agent, ada)
	must(t, err)
	erased, err := s.Withdraw(ctx, channel, agent, bob)
	must(t, err)
	if !withdrawn || erased {
		t.Errorf("ada withdrew %v, bob's kept yes withdrawn %v", withdrawn, erased)
	}
}

func noticing(t *testing.T, s invocations.Store, agent, ada, bob uuid.UUID) {
	ctx := t.Context()
	must(t, s.PutNotice(ctx, invocations.Notice{PersonID: ada, AgentID: agent, Host: "agent.example", ShownAt: at(1)}))
	must(t, s.PutNotice(ctx, invocations.Notice{PersonID: ada, AgentID: agent, Host: "new.example", ShownAt: at(2)}))
	n, ok, err := s.NoticeOf(ctx, ada, agent)
	must(t, err)
	_, none, err := s.NoticeOf(ctx, bob, agent)
	must(t, err)
	if !ok || none || n.Host != "new.example" || !n.ShownAt.Equal(at(2)) {
		t.Errorf("notice %+v, %v; bob's %v", n, ok, none)
	}
}

func opting(t *testing.T, s invocations.Store, agent, ada, bob uuid.UUID) {
	ctx := t.Context()
	must(t, s.PutOptIn(ctx, invocations.Envelope{AgentID: agent, Version: 1, OptedInBy: ada, OptedInAt: at(1)}))
	must(t, s.PutOptIn(ctx, invocations.Envelope{AgentID: agent, Version: 2, Askers: invocations.AskersOwner, OptedInBy: bob, OptedInAt: at(2)}))
	other := uuid.NewV7()
	must(t, s.PutOptIn(ctx, invocations.Envelope{AgentID: other, Version: 1, OptedInBy: ada, OptedInAt: at(3)}))
	es, err := s.EnvelopesOf(ctx, []uuid.UUID{agent, uuid.NewV7()})
	must(t, err)
	if len(es) != 1 || es[0].AgentID != agent || es[0].Version != 2 || es[0].Askers != invocations.AskersOwner || es[0].OptedInBy != bob {
		t.Errorf("opt-ins %+v", es)
	}
	both, err := s.EnvelopesOf(ctx, []uuid.UUID{agent, other})
	must(t, err)
	// An opt-in without a choice keeps the column's default, as the
	// release before writes it.
	if len(both) != 2 || both[0].Askers == "" || both[1].Askers == "" ||
		both[slices.IndexFunc(both, func(e invocations.Envelope) bool { return e.AgentID == other })].Askers != invocations.AskersKept {
		t.Errorf("the opt-ins of both: %+v", both)
	}
	out, err := s.OptOut(ctx, agent)
	must(t, err)
	left, err := s.EnvelopesOf(ctx, []uuid.UUID{agent})
	must(t, err)
	outAgain, err := s.OptOut(ctx, agent)
	must(t, err)
	if !out || len(left) != 0 || outAgain {
		t.Errorf("opted out %v, still in %v, twice %v", out, left, outAgain)
	}
}

// logging: the log reads newest first, a page after another, by agents
// and by conversation.
func logging(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	channel, other, agent, another := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first, second, third := invocation(agent, uuid.NewV7(), channel, 1), invocation(another, uuid.NewV7(), channel, 2), invocation(agent, uuid.NewV7(), other, 3)
	for _, i := range []invocations.Invocation{first, second, third} {
		must(t, s.OpenInvocation(ctx, i))
	}
	ids := func(all []invocations.Invocation) []uuid.UUID {
		out := make([]uuid.UUID, len(all))
		for i, inv := range all {
			out[i] = inv.ID
		}
		return out
	}
	both := invocations.LogFilter{Agents: []uuid.UUID{agent, another}}
	page, err := s.Log(ctx, both, uuid.UUID{}, 2)
	must(t, err)
	next, err := s.Log(ctx, both, page[len(page)-1].ID, 2)
	must(t, err)
	if !slices.Equal(ids(page), []uuid.UUID{third.ID, second.ID}) || !slices.Equal(ids(next), []uuid.UUID{first.ID}) {
		t.Errorf("pages %v, %v", ids(page), ids(next))
	}
	byAgent, err := s.Log(ctx, invocations.LogFilter{Agents: []uuid.UUID{agent}}, uuid.UUID{}, 10)
	must(t, err)
	byChannel, err := s.Log(ctx, invocations.LogFilter{Channel: channel}, uuid.UUID{}, 10)
	must(t, err)
	none, err := s.Log(ctx, invocations.LogFilter{Agents: []uuid.UUID{}}, uuid.UUID{}, 10)
	must(t, err)
	if !slices.Equal(ids(byAgent), []uuid.UUID{third.ID, first.ID}) || !slices.Equal(ids(byChannel), []uuid.UUID{second.ID, first.ID}) || len(none) != 0 {
		t.Errorf("by agent %v, by channel %v, of no agent %v", ids(byAgent), ids(byChannel), ids(none))
	}
}

// counting: the askers and conversations with the most counted
// invocations since a time, most first; an uncapped trigger and a wake
// no person asked are no asker's.
func counting(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	agent, ada, bob, channel, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	member := invocation(agent, bob, other, 5003)
	member.Trigger = invocations.TriggerMembership
	for _, i := range []invocations.Invocation{
		invocation(agent, ada, channel, 4990), invocation(agent, ada, channel, 5001), invocation(agent, ada, other, 5002),
		invocation(agent, bob, channel, 5002), invocation(agent, uuid.UUID{}, other, 5003), member,
	} {
		must(t, s.OpenInvocation(ctx, i))
	}
	askers, channels, err := s.Busiest(ctx, []string{"membership"}, at(5000), 10)
	must(t, err)
	mine := func(all []invocations.CapUsed, ids ...uuid.UUID) []invocations.CapUsed {
		return slices.DeleteFunc(all, func(u invocations.CapUsed) bool { return !slices.Contains(ids, u.ID) })
	}
	gotAskers, gotChannels := mine(askers, ada, bob), mine(channels, channel, other)
	if !slices.Equal(gotAskers, []invocations.CapUsed{{ID: ada, Used: 2}, {ID: bob, Used: 1}}) ||
		len(gotChannels) != 2 || gotChannels[0].Used != 2 || gotChannels[1].Used != 2 {
		t.Errorf("askers %v, channels %v", gotAskers, gotChannels)
	}
}

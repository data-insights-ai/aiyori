// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"cmp"
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// WorkContract is what the work role does with a Store: it decides a wake
// on a conversation's rules and an agent's opt-in and adds a run's cost.
// open returns two stores on one empty database: the api's, which writes
// what the work role then reads, and the work role's.
func WorkContract(t *testing.T, open func(t *testing.T) (api, work invocations.Store)) {
	t.Run("the yeses, the opt-in and a run's cost read back", func(t *testing.T) {
		api, work := open(t)
		admitting(t, api, work)
	})
}

// admitting: a conversation's rules carry every yes to the agent there,
// an erased member's marked; an agent's opt-in reads back; a run's cost
// adds up on the invocation of its reply.
func admitting(t *testing.T, api, work invocations.Store) {
	ctx := t.Context()
	channel, agent, yes, erased := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, c := range []invocations.Consent{
		{ChannelID: channel, AgentID: agent, MemberID: yes, SaidAt: at(1)},
		{ChannelID: channel, AgentID: agent, MemberID: erased, SaidAt: at(1)},
		{ChannelID: channel, AgentID: uuid.NewV7(), MemberID: yes, SaidAt: at(1)},
	} {
		must(t, api.SayYes(ctx, c))
	}
	must(t, api.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		return tx.EraseConsents(ctx, []uuid.UUID{erased}, records.HeldScope{Channels: []uuid.UUID{channel}}, at(2))
	}))
	r, err := work.Rules(ctx, channel, agent)
	// The erased one last.
	slices.SortFunc(r.Yeses, func(a, b invocations.Yes) int { return cmp.Compare(rank(a.Erased), rank(b.Erased)) })
	want := []invocations.Yes{{Member: yes}, {Member: erased, Erased: true}}
	if err != nil || !slices.Equal(r.Yeses, want) {
		t.Errorf("yeses %+v, %v; want %+v", r.Yeses, err, want)
	}
	none, err := work.EnvelopesOf(ctx, []uuid.UUID{agent})
	if err != nil || len(none) != 0 {
		t.Errorf("an opt-in nobody gave: %v, %v", none, err)
	}
	must(t, api.OptIn(ctx, invocations.Envelope{AgentID: agent, Version: 1, OptedInBy: yes, OptedInAt: at(3)}))
	es, err := work.EnvelopesOf(ctx, []uuid.UUID{agent})
	if err != nil || len(es) != 1 || es[0].Version != 1 || es[0].OptedInBy != yes {
		t.Errorf("the opt-in %+v, %v", es, err)
	}
	run := invocation(agent, yes, channel, 4)
	run.ReplyID, run.Runtime, run.Host = uuid.NewV7(), invocations.RuntimeHosted, ""
	must(t, work.OpenInvocation(ctx, run))
	must(t, work.AddCost(ctx, run.ReplyID, 0.25))
	must(t, work.AddCost(ctx, run.ReplyID, 0.5))
	must(t, work.AddCost(ctx, uuid.NewV7(), 1))
	got, err := api.InvocationsOf(ctx, []uuid.UUID{agent})
	if err != nil || len(got) != 1 || got[0].Cost == nil || *got[0].Cost != 0.75 {
		t.Errorf("the run's cost: %+v, %v", got, err)
	}
}

func rank(b bool) int {
	if b {
		return 1
	}
	return 0
}

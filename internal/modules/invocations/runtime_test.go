// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"context"
	"maps"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// The root derives the runtime as its part does: keys never make an
// integration's account external.
func TestRuntimeOfAnAccount(t *testing.T) {
	external := invocations.Account{Kind: identity.KindService, Webhook: true, OptedIn: true}
	got := invocations.RuntimeOf(external)
	if got != invocations.RuntimeExternal {
		t.Errorf("an opted-in service account is %q", got)
	}
	external.Integration = true
	got = invocations.RuntimeOf(external)
	if got != invocations.RuntimeNone {
		t.Errorf("an integration's account is %q", got)
	}
}

// reads counts the reads the runtimes are derived from, by kind.
type reads struct{ agents, webhooks, envelopes int }

type countedAgents struct {
	invocationstest.Agents
	n *reads
}

func (c countedAgents) AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]invocations.Agent, error) {
	c.n.agents++
	return c.Agents.AgentsOf(ctx, ids)
}

type countedWebhooks struct {
	invocationstest.Webhooks
	n *reads
}

func (c countedWebhooks) WebhooksOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]invocations.Webhook, error) {
	c.n.webhooks++
	return c.Webhooks.WebhooksOf(ctx, ids)
}

type countedStore struct {
	*invocationstest.Store
	n *reads
}

func (c countedStore) EnvelopesOf(ctx context.Context, ids []uuid.UUID) ([]invocations.Envelope, error) {
	c.n.envelopes++
	return c.Store.EnvelopesOf(ctx, ids)
}

// A list of users describes its service accounts with one read of each
// kind, however many it holds: no read per account. An integration's
// account is a workflow's, no agent; every other one an external agent,
// askable with a webhook and the opt-in.
func TestAListDerivesItsRuntimesInOneReadOfEachKind(t *testing.T) {
	store := invocationstest.NewStore()
	opted, hooked, bot, plain := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	err := store.PutOptIn(t.Context(), invocations.Envelope{AgentID: opted, Version: invocations.EnvelopeVersion, OptedInAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	service := invocations.Account{Kind: identity.KindService}
	var n reads
	s := invocations.NewService(invocations.Ports{
		Store: countedStore{store, &n}, Now: time.Now,
		Agents: countedAgents{invocationstest.Agents{opted: {Account: service}, hooked: {Account: service}, bot: {Account: service}, plain: {Account: service}}, &n},
		Webhooks: countedWebhooks{invocationstest.Webhooks{
			Hosts:        map[uuid.UUID]string{opted: "agent.example", hooked: "agent.example", bot: "agent.example"},
			Integrations: []uuid.UUID{bot},
		}, &n},
	})
	got, err := s.DescribeServices(t.Context(), []uuid.UUID{opted, hooked, bot, plain})
	if err != nil {
		t.Fatal(err)
	}
	agent := func(askers invocations.Askers, host string) identity.Described {
		return identity.Described{Party: identity.PartyAgent, Runtime: identity.RuntimeExternal, Askable: askers != "", Askers: string(askers), Host: host}
	}
	want := map[uuid.UUID]identity.Described{
		// The organization's agent: everyone asks it.
		opted: agent(invocations.AskersEveryone, "agent.example"), hooked: agent("", "agent.example"), bot: {Party: identity.PartyWorkflow}, plain: agent("", ""),
	}
	if !maps.Equal(got, want) {
		t.Errorf("runtimes %v, want %v", got, want)
	}
	if n != (reads{1, 1, 1}) {
		t.Errorf("four agents took %+v reads, want one of each kind", n)
	}
}

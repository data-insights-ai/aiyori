// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// invoking is a harness whose commands are logged in an in-memory
// invocations module that knows the kinds of the accounts in kinds.
func invoking(t *testing.T) (*integrationstest.Harness, *invocationstest.Store, map[uuid.UUID]identity.Kind) {
	t.Helper()
	store := invocationstest.NewStore()
	kinds := map[uuid.UUID]identity.Kind{}
	var h *integrationstest.Harness
	inv := invocations.NewService(invocations.Ports{
		Store: store, Now: func() time.Time { return h.Now }, Accounts: invocationstest.Accounts{Of: kinds},
	})
	h = integrationstest.NewHarness(t, integrations.WithInvocations(inv))
	return h, store, kinds
}

// A slash command's call is an invocation of the command's account, an
// agent of runtime none (ADR 0040, step 3): asked by the caller in the
// conversation, one hop deep for a person, and closed as its call ended.
func TestACommandsCallIsAnInvocationOfItsAgent(t *testing.T) {
	h, store, kinds := invoking(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"markdown":"Deploying"}`)}, nil
	}
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	alice, aliceID := h.Member()
	kinds[aliceID] = identity.KindPerson
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy", Arguments: "prod"}); err != nil {
		t.Fatal(err)
	}
	logged := store.Invocations()
	if len(logged) != 1 {
		t.Fatalf("logged %+v", logged)
	}
	got := logged[0]
	if got.AgentID != cmd.AccountID || got.AskerID != aliceID || got.ChannelID != c.ID || got.Trigger != invocations.TriggerCommand ||
		got.Runtime != invocations.RuntimeNone || got.Hops != 1 || got.Outcome != invocations.OutcomeDelivered {
		t.Errorf("logged %+v", got)
	}
	if d := h.Store.AllDeliveries(); len(d) != 1 || d[0].InvocationID != got.ID {
		t.Errorf("deliveries %+v", d)
	}
}

// A command whose service fails closes its invocation as failed.
func TestAFailedCommandsInvocationClosesAsFailed(t *testing.T) {
	h, store, kinds := invoking(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{}, egress.ErrBlocked }
	admin, _ := h.Admin()
	command(h, admin, "deploy", module.SlashPublic)
	alice, aliceID := h.Member()
	kinds[aliceID] = identity.KindPerson
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"}); !errors.Is(err, integrations.ErrUnavailable) {
		t.Fatalf("run: %v", err)
	}
	if logged := store.Invocations(); len(logged) != 1 || logged[0].Outcome != invocations.OutcomeFailed {
		t.Errorf("logged %+v", logged)
	}
}

// An agent whose own calls in the conversation are as deep as
// chat.MaxAgentDepth calls no command there: the call is refused and
// logged, and nothing goes out.
func TestACommandTooDeepCallsNothing(t *testing.T) {
	h, store, kinds := invoking(t)
	admin, _ := h.Admin()
	command(h, admin, "deploy", module.SlashPublic)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	bot, botID := h.Member()
	kinds[botID] = identity.KindService
	if _, err := h.Parts.AddMember(alice, c.ID, botID); err != nil {
		t.Fatal(err)
	}
	deep := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: botID, ChannelID: c.ID, Trigger: invocations.TriggerMention, Hops: chat.MaxAgentDepth,
		Grant: invocations.Grant{Reach: invocations.ReachMessage}, Runtime: invocations.RuntimeExternal,
	}
	if err := store.OpenInvocation(t.Context(), deep); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Commands.RunCommand(bot, c.ID, module.SlashRun{Name: "deploy"}); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("run: %v", err)
	}
	if n := len(h.Sender.Requests()); n != 0 {
		t.Errorf("sent %d", n)
	}
	if logged := store.Invocations(); len(logged) != 2 || logged[1].Outcome != invocations.OutcomeRefused {
		t.Errorf("logged %+v", logged)
	}
}

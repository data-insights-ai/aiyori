// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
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

// calling registers the public command /deploy, whose service answers
// with answer, and returns a person's channel to call it in.
func calling(
	t *testing.T, answer func(egress.Request) (egress.Response, error),
) (*integrationstest.Harness, *invocationstest.Store, context.Context, chat.ChannelView, integrations.Issued) {
	t.Helper()
	h, store, kinds := invoking(t)
	h.Sender.Answer = answer
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	alice, aliceID := h.Member()
	kinds[aliceID] = identity.KindPerson
	return h, store, alice, h.Channel(alice, "ops", chat.KindPublic), cmd
}

// closedAs checks the one logged invocation's outcome.
func closedAs(t *testing.T, store *invocationstest.Store, want invocations.Outcome) {
	t.Helper()
	logged := store.Invocations()
	if len(logged) != 1 || logged[0].Outcome != want {
		t.Errorf("logged %+v, want %q", logged, want)
	}
}

// A slash command's call is an invocation of the command's account, an
// agent of runtime none (ADR 0040, step 3): asked by the caller in the
// conversation, one hop deep for a person, and closed as its call ended.
func TestACommandsCallIsAnInvocationOfItsAgent(t *testing.T) {
	h, store, alice, c, cmd := calling(t, func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"markdown":"Deploying"}`)}, nil
	})
	_, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy", Arguments: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	logged := store.Invocations()
	if len(logged) != 1 {
		t.Fatalf("logged %+v", logged)
	}
	got := logged[0]
	if got.AgentID != cmd.AccountID || got.ChannelID != c.ID || got.Trigger != invocations.TriggerCommand ||
		got.Runtime != invocations.RuntimeNone || got.Hops != 1 || got.Outcome != invocations.OutcomeDelivered {
		t.Errorf("logged %+v", got)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].InvocationID != got.ID {
		t.Errorf("deliveries %+v", d)
	}
}

// A command whose service fails, or does not answer in time, closes its
// invocation as failed.
func TestAFailedCommandsInvocationClosesAsFailed(t *testing.T) {
	for name, failure := range map[string]error{"refused": egress.ErrBlocked, "timed out": context.DeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			h, store, alice, c, _ := calling(t, func(egress.Request) (egress.Response, error) { return egress.Response{}, failure })
			_, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"})
			if !errors.Is(err, integrations.ErrUnavailable) {
				t.Fatalf("run: %v", err)
			}
			closedAs(t, store, invocations.OutcomeFailed)
		})
	}
}

// A call that reached the service was delivered, even when its answer
// cannot be posted.
func TestACommandWhoseAnswerFailsToPostWasDelivered(t *testing.T) {
	long, err := json.Marshal(map[string]string{"markdown": strings.Repeat("x", chat.MaxMarkdown+1)})
	if err != nil {
		t.Fatal(err)
	}
	h, store, alice, c, _ := calling(t, func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: long}, nil
	})
	_, err = h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"})
	if err == nil {
		t.Fatal("an answer too long was posted")
	}
	closedAs(t, store, invocations.OutcomeDelivered)
}

// A call that panics still closes its invocation, so no open firing
// raises the depth of the command's messages for good.
func TestACommandThatPanicsClosesItsInvocation(t *testing.T) {
	h, store, alice, c, _ := calling(t, func(egress.Request) (egress.Response, error) { panic("the sender broke") })
	run := func() (recovered any) {
		defer func() { recovered = recover() }()
		_, _ = h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"})
		return nil
	}
	recovered := run()
	if recovered == nil {
		t.Fatal("the panic was swallowed")
	}
	closedAs(t, store, invocations.OutcomeFailed)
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
	_, err := h.Parts.AddMember(alice, c.ID, botID)
	if err != nil {
		t.Fatal(err)
	}
	deep := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: botID, ChannelID: c.ID, Trigger: invocations.TriggerMention, Hops: chat.MaxAgentDepth,
		Grant: invocations.Grant{Reach: invocations.ReachMessage}, Runtime: invocations.RuntimeExternal,
	}
	err = store.OpenInvocation(t.Context(), deep)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Commands.RunCommand(bot, c.ID, module.SlashRun{Name: "deploy"})
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("run: %v", err)
	}
	sent := len(h.Sender.Requests())
	if sent != 0 {
		t.Errorf("sent %d", sent)
	}
	logged := store.Invocations()
	if len(logged) != 2 || logged[1].Outcome != invocations.OutcomeRefused {
		t.Errorf("logged %+v", logged)
	}
}

// Deleting a command closes its agent's calls still open.
func TestADeletedCommandClosesItsOpenCalls(t *testing.T) {
	h, store, _ := invoking(t)
	admin, _ := h.Admin()
	cmd := command(h, admin, "deploy", module.SlashPublic)
	open := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: cmd.AccountID, ChannelID: uuid.NewV7(), Member: true, Trigger: invocations.TriggerCommand, Hops: 1,
		Grant: invocations.Grant{Reach: invocations.ReachMessage}, Runtime: invocations.RuntimeNone,
	}
	err := store.OpenInvocation(t.Context(), open)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Service.Delete(admin, integrations.CommandsEvent(), cmd.Integration)
	if err != nil {
		t.Fatal(err)
	}
	closedAs(t, store, invocations.OutcomeAgentUnreachable)
}

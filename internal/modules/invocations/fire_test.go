// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// firing is a service whose caps allow one call per key, with a person
// and an agent it knows the kinds of.
func firing(t *testing.T) (*invocations.Service, *invocationstest.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	store := invocationstest.NewStore()
	person, agent := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := invocations.NewService(invocations.Ports{
		Store: store, Now: func() time.Time { return now }, Caps: invocations.Caps{PerAsker: once{}, PerChannel: once{}},
		Accounts: invocationstest.Accounts{Of: map[uuid.UUID]identity.Kind{person: identity.KindPerson, agent: identity.KindService}},
	})
	return s, store, person, agent
}

// An outgoing webhook's firing and a slash command's call are
// invocations of the integration's agent of runtime none: logged with
// asker, conversation and trigger, as a member reads, not capped, one hop
// deeper than the message (a command: than its asker's messages), and
// closed as their delivery ended. No envelope goes to either.
func TestAnIntegrationsFiringIsAnUncappedInvocation(t *testing.T) {
	s, store, person, _ := firing(t)
	ctx := t.Context()
	channel, message := uuid.NewV7(), uuid.NewV7()
	for range 3 {
		hook := invocations.Firing{
			ID: uuid.NewV7(), Agent: uuid.NewV7(), Asker: person, Channel: channel, Message: message,
			Trigger: invocations.TriggerOutgoingWebhook, Depth: 1,
		}
		fired, err := s.Fire(ctx, hook)
		if err != nil || !fired {
			t.Fatalf("the webhook fired %v, %v", fired, err)
		}
		got, err := store.Invocation(ctx, hook.ID)
		if err != nil || got.AgentID != hook.Agent || got.AskerID != person || got.ChannelID != channel || got.MessageID != message ||
			got.Trigger != invocations.TriggerOutgoingWebhook || !got.Member || got.Runtime != invocations.RuntimeNone || got.Hops != 2 ||
			got.Grant != (invocations.Grant{Reach: invocations.ReachMessage}) || got.Outcome != "" {
			t.Errorf("logged %+v, %v", got, err)
		}
		err = s.Delivered(ctx, hook.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		got, err = store.Invocation(ctx, hook.ID)
		if err != nil || got.Outcome != invocations.OutcomeDelivered {
			t.Errorf("closed as %q, %v", got.Outcome, err)
		}
	}
	command := invocations.Firing{ID: uuid.NewV7(), Agent: uuid.NewV7(), Asker: person, Channel: channel, Trigger: invocations.TriggerCommand}
	fired, err := s.Fire(ctx, command)
	if err != nil || !fired {
		t.Fatalf("the command fired %v, %v", fired, err)
	}
	got, err := store.Invocation(ctx, command.ID)
	if err != nil || got.Hops != 1 || got.MessageID != (uuid.UUID{}) || got.Trigger != invocations.TriggerCommand {
		t.Errorf("a person's command logged %+v, %v", got, err)
	}
	external, err := s.ExternalOf(ctx, message)
	if err != nil || len(external) != 0 {
		t.Errorf("envelopes for %+v, %v", external, err)
	}
}

// A firing past chat.MaxAgentDepth is refused like every invocation and
// logged closed as refused: a message that deep, or a command an agent
// runs while its own calls there are that deep.
func TestAFiringTooDeepIsRefusedAndLogged(t *testing.T) {
	s, store, _, agent := firing(t)
	ctx := t.Context()
	channel := uuid.NewV7()
	hook := invocations.Firing{
		ID: uuid.NewV7(), Agent: uuid.NewV7(), Asker: agent, Channel: channel, Message: uuid.NewV7(),
		Trigger: invocations.TriggerOutgoingWebhook, Depth: chat.MaxAgentDepth,
	}
	fired, err := s.Fire(ctx, hook)
	if err != nil || fired {
		t.Fatalf("fired %v, %v", fired, err)
	}
	got, err := store.Invocation(ctx, hook.ID)
	if err != nil || got.Outcome != invocations.OutcomeRefused || got.ClosedAt.IsZero() {
		t.Errorf("logged %+v, %v", got, err)
	}
	deep := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: uuid.NewV7(), ChannelID: channel, Trigger: invocations.TriggerMention,
		Hops: chat.MaxAgentDepth, Grant: invocations.Grant{Reach: invocations.ReachMessage}, Runtime: invocations.RuntimeExternal,
	}
	err = store.OpenInvocation(ctx, deep)
	if err != nil {
		t.Fatal(err)
	}
	command := invocations.Firing{ID: uuid.NewV7(), Agent: uuid.NewV7(), Asker: agent, Channel: channel, Trigger: invocations.TriggerCommand}
	fired, err = s.Fire(ctx, command)
	if err != nil || fired {
		t.Errorf("an agent's command that deep fired %v, %v", fired, err)
	}
}

// Fire logs only an integration's triggers.
func TestFireTakesOnlyAnIntegrationsTrigger(t *testing.T) {
	s, _, person, _ := firing(t)
	_, err := s.Fire(t.Context(), invocations.Firing{
		ID: uuid.NewV7(), Agent: uuid.NewV7(), Asker: person, Channel: uuid.NewV7(), Trigger: invocations.TriggerMention,
	})
	if err == nil {
		t.Error("a mention fired")
	}
}

// An integration that goes closes its agent's firings still open as
// agentUnreachable: their deliveries go with it, so nothing else would
// close them, and they would raise the depth of its messages forever.
func TestARemovedIntegrationClosesItsOpenFirings(t *testing.T) {
	s, store, person, _ := firing(t)
	ctx := t.Context()
	agent, channel := uuid.NewV7(), uuid.NewV7()
	hook := invocations.Firing{
		ID: uuid.NewV7(), Agent: agent, Asker: person, Channel: channel, Message: uuid.NewV7(), Trigger: invocations.TriggerOutgoingWebhook,
	}
	_, err := s.Fire(ctx, hook)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Removed(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Invocation(ctx, hook.ID)
	if err != nil || got.Outcome != invocations.OutcomeAgentUnreachable {
		t.Errorf("closed as %q, %v", got.Outcome, err)
	}
	hops, err := store.OpenHops(ctx, agent, channel)
	if err != nil || len(hops) != 0 {
		t.Errorf("open hops %v, %v", hops, err)
	}
}

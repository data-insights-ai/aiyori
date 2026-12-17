// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/wire"
)

// built is the module on store with core, and what it provides.
func built(t *testing.T, core module.Core, store *invocationstest.Store) module.Provides {
	t.Helper()
	p, err := wire.On(func(module.Core) invocations.Store { return store }).Configure(&module.Env{})(core)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// opened is an open external call with its handle in store.
func opened(t *testing.T, store *invocationstest.Store) invocations.Invocation {
	t.Helper()
	inv := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: uuid.NewV7(), AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage},
		Runtime: invocations.RuntimeExternal, Host: "agent.example", CreatedAt: time.Now(),
	}
	err := store.OpenInvocation(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = invocations.NewService(invocations.Ports{Store: store}).Issue(t.Context(), inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

// The module hears the core's events that end read handles: an edited or
// deleted mention and a changed key close the call and end its handle;
// an event without the ids it is scoped by fails, to be tried again.
func TestTheModuleHearsTheEventsThatEndHandles(t *testing.T) {
	for _, tc := range []struct {
		event   module.CoreEvent
		payload func(invocations.Invocation) string
		reason  invocations.EndReason
	}{
		{module.CoreEvent(chat.MessageEdited), func(i invocations.Invocation) string {
			return `{"type":"message.edited","messageId":"` + i.MessageID.String() + `"}`
		}, invocations.EndMentionEdited},
		{module.CoreEvent(chat.MessageDeleted), func(i invocations.Invocation) string {
			return `{"type":"message.deleted","messageId":"` + i.MessageID.String() + `"}`
		}, invocations.EndMentionDeleted},
		{module.CoreEvent(identity.APIKeysChanged), func(i invocations.Invocation) string {
			return `{"type":"api_keys.changed","userId":"` + i.AgentID.String() + `"}`
		}, invocations.EndAccessRevoked},
	} {
		t.Run(string(tc.event), func(t *testing.T) {
			store := invocationstest.NewStore()
			p := built(t, moduletest.Core(t), store)
			inv := opened(t, store)
			hear := p.Hears[tc.event]
			if hear == nil {
				t.Fatalf("not heard: %v", p.Hears)
			}
			err := hear(t.Context(), []byte(`{"type":"`+string(tc.event)+`"}`))
			if err == nil {
				t.Error("heard without its ids")
			}
			err = hear(t.Context(), []byte(tc.payload(inv)))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := store.Invocation(t.Context(), inv.ID)
			h, _, _ := store.HandleOf(t.Context(), inv.ID)
			if got.Outcome == "" || h.EndReason != tc.reason {
				t.Errorf("the call %q, its handle ended for %q", got.Outcome, h.EndReason)
			}
		})
	}
	p := built(t, moduletest.Core(t), invocationstest.NewStore())
	for _, e := range []module.CoreEvent{module.CoreEvent(identity.AccountDisabled), module.CoreEvent(chat.MemberRemoved)} {
		if p.Hears[e] == nil {
			t.Errorf("%s is not heard", e)
		}
	}
	err := p.Hears[module.CoreEvent(chat.MemberRemoved)](t.Context(), []byte(`{"type":"member.removed","userId":"`+uuid.NewV7().String()+`"}`))
	if err == nil {
		t.Error("a member removed from no channel is heard")
	}
}

// switches are switches a test turns; asked hears each Changed, which the
// watcher asks for before it waits for the next change.
type switches struct {
	mu      sync.Mutex
	off     bool
	changed chan struct{}
	asked   chan struct{}
}

func (s *switches) On(string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off
}

func (s *switches) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked <- struct{}{}
	return s.changed
}

func (s *switches) turnOff() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off = true
	close(s.changed)
	s.changed = make(chan struct{})
}

// Switching integrations off ends every external agent's handles and
// closes their calls at once, before the sweep's next round.
func TestSwitchingIntegrationsOffEndsTheHandlesAtOnce(t *testing.T) {
	store := invocationstest.NewStore()
	sw := &switches{changed: make(chan struct{}), asked: make(chan struct{}, 4)}
	core := moduletest.Core(t)
	core.Switches = sw
	tasks := map[string]func(context.Context) error{}
	core.Background = func(name string, task func(context.Context) error) { tasks[name] = task }
	built(t, core, store)
	watch := tasks["invocation-integrations-off"]
	if watch == nil {
		t.Fatalf("no watcher among %v", tasks)
	}
	inv := opened(t, store)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- watch(ctx) }()
	<-sw.asked // the first round, integrations on
	got, _ := store.Invocation(t.Context(), inv.ID)
	if got.Outcome != "" {
		t.Fatalf("closed while integrations is on: %q", got.Outcome)
	}
	sw.turnOff()
	<-sw.asked // the round after the change, which ended the handles
	cancel()
	err := <-done
	if err != nil {
		t.Error(err)
	}
	got, _ = store.Invocation(t.Context(), inv.ID)
	h, _, _ := store.HandleOf(t.Context(), inv.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable || h.EndReason != invocations.EndIntegrationsOff {
		t.Errorf("the call %q, its handle ended for %q", got.Outcome, h.EndReason)
	}
}

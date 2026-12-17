// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// once allows one action per key.
type once map[string]bool

func (o once) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	seen := o[key]
	o[key] = true
	return !seen, time.Hour, nil
}

func admitting(caps invocations.Caps) *invocations.Service {
	return invocations.NewService(invocations.Ports{Store: invocationstest.NewStore(), Caps: caps})
}

var all = invocations.Grant{Reach: invocations.ReachConversation, Documents: true}

// mention is a member's mention of an organization's agent of rt in a
// channel where the workspace allows mention without membership.
func mention(rt invocations.Runtime, depth int) invocations.Ask {
	return invocations.Ask{
		Runtime: rt, Kind: invocations.KindChannel, AskerMember: true, Workspace: true,
		AskerReads: all, OwnerReads: all, GuestReads: all,
		Trigger: invocations.TriggerMention, AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(), Depth: depth,
	}
}

// An invocation is one hop deeper than its message, and refused past
// chat.MaxAgentDepth for every runtime, a member too.
func TestAdmitRefusesAChainTooDeep(t *testing.T) {
	s := admitting(invocations.Caps{})
	for _, rt := range []invocations.Runtime{invocations.RuntimeHosted, invocations.RuntimeExternal, invocations.RuntimeNone} {
		ask := mention(rt, chat.MaxAgentDepth)
		ask.AgentMember = true
		got, err := s.Admit(t.Context(), ask)
		if err != nil || got.Admitted() || got.Refused != invocations.RefusedTooDeep || got.Refused.Outcome() != invocations.OutcomeRefused {
			t.Errorf("%s: %+v, %v", rt, got, err)
		}
		ask.Depth = chat.MaxAgentDepth - 1
		got, err = s.Admit(t.Context(), ask)
		if err != nil || !got.Admitted() || !got.Member || got.Hops != chat.MaxAgentDepth {
			t.Errorf("%s one less deep: %+v, %v", rt, got, err)
		}
	}
	got, err := s.Admit(t.Context(), mention(invocations.RuntimeExternal, 0))
	if err != nil || got.Hops != 1 || got.Grant != (invocations.Grant{Reach: invocations.ReachMessage}) {
		t.Errorf("a person's mention: %+v, %v", got, err)
	}
}

// The grant's rules refuse with their reason; a switched-off module
// closes the reply as agentUnreachable.
func TestAdmitRefusesWhatTheGrantRulesRefuse(t *testing.T) {
	s := admitting(invocations.Caps{})
	ask := mention(invocations.RuntimeExternal, 0)
	ask.IntegrationsOff = true
	got, err := s.Admit(t.Context(), ask)
	if err != nil || got.Refused != invocations.RefusedModuleOff || got.Refused.Outcome() != invocations.OutcomeAgentUnreachable {
		t.Errorf("integrations off: %+v, %v", got, err)
	}
	ask = mention(invocations.RuntimeExternal, 0)
	ask.Encrypted = true
	got, err = s.Admit(t.Context(), ask)
	if err != nil || got.Refused != invocations.RefusedEncrypted || got.Refused.Outcome() != invocations.OutcomeRefused {
		t.Errorf("encrypted: %+v, %v", got, err)
	}
}

// An admitted invocation counts against the caps; a refused one does
// not, and a member's call, a delivery to a member or an integration's
// firing never.
func TestAdmitCountsAgainstTheCaps(t *testing.T) {
	s := admitting(invocations.Caps{PerAsker: once{}, PerChannel: once{}})
	ask := mention(invocations.RuntimeExternal, 0)
	refused := ask
	refused.Workspace = false
	got, err := s.Admit(t.Context(), refused)
	if err != nil || got.Refused != invocations.RefusedWorkspaceOff {
		t.Fatalf("refused: %+v, %v", got, err)
	}
	got, err = s.Admit(t.Context(), ask)
	if err != nil || !got.Admitted() {
		t.Fatalf("the first after a refusal: %+v, %v", got, err)
	}
	got, err = s.Admit(t.Context(), ask)
	if err != nil || got.Refused != invocations.RefusedCapped || got.RetryAfter != time.Hour {
		t.Errorf("the second: %+v, %v", got, err)
	}
	for _, trigger := range []invocations.Trigger{
		invocations.TriggerMembership, invocations.TriggerOutgoingWebhook, invocations.TriggerCommand, invocations.TriggerMention,
	} {
		member := ask
		member.AgentMember, member.Trigger = true, trigger
		got, err = s.Admit(t.Context(), member)
		if err != nil || !got.Admitted() {
			t.Errorf("%s: %+v, %v", trigger, got, err)
		}
	}
	for _, trigger := range []invocations.Trigger{
		invocations.TriggerDirect, invocations.TriggerObserve, invocations.TriggerEventRule, invocations.TriggerWorkflow,
	} {
		capped := ask
		capped.Trigger = trigger
		got, err = s.Admit(t.Context(), capped)
		if err != nil || got.Refused != invocations.RefusedCapped {
			t.Errorf("%s: %+v, %v", trigger, got, err)
		}
	}
}

// A consent marked erased for a hold is no yes in Request.
func TestAnErasedConsentIsNoYesToAdmit(t *testing.T) {
	member := uuid.NewV7()
	ask := mention(invocations.RuntimeExternal, 0)
	ask.Kind, ask.Members = invocations.KindDirect, []uuid.UUID{member}
	yes := invocations.Consent{MemberID: member, SaidAt: time.Now()}
	ask.Yeses = []invocations.Yes{invocations.YesOf(yes)}
	s := admitting(invocations.Caps{})
	got, err := s.Admit(t.Context(), ask)
	if err != nil || got.Grant.Reach != invocations.ReachConversation {
		t.Errorf("with the yes: %+v, %v", got, err)
	}
	yes.ErasedAt = time.Now()
	ask.Yeses = []invocations.Yes{invocations.YesOf(yes)}
	got, err = s.Admit(t.Context(), ask)
	if err != nil || got.Grant.Reach != invocations.ReachMessage {
		t.Errorf("with the erased yes: %+v, %v", got, err)
	}
}

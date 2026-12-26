// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package admission_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// hops are the open hops of each agent; the store reads nothing else.
type hops map[uuid.UUID][]int

func (h hops) LockRules(context.Context, revoke.RuleLock) error { return nil }

func (h hops) Rules(context.Context, uuid.UUID, uuid.UUID) (rules.Rules, error) {
	return rules.Rules{}, nil
}

func (h hops) OpenInvocation(context.Context, calllog.Invocation) error { return nil }

func (h hops) OpenWithoutMembership(context.Context, uuid.UUID, uuid.UUID) ([]calllog.Invocation, error) {
	return nil, nil
}

func (h hops) OpenHops(_ context.Context, agent, _ uuid.UUID) ([]int, error) { return h[agent], nil }

func (h hops) StepCalls(context.Context, uuid.UUID, time.Time) ([]calllog.Invocation, error) {
	return nil, nil
}

func (h hops) AnswerStepCall(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	return false, nil
}

func (h hops) AnswerTo(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, time.Time) (uuid.UUID, error) {
	return uuid.UUID{}, nil
}

func (h hops) LockStepCalls(context.Context, uuid.UUID) error { return nil }

func (h hops) EndHandles(context.Context, handles.Scope, handles.Reason, time.Time) (int, error) {
	return 0, nil
}

// A person's message has depth 0, an agent's the highest hops of its
// open calls there and at least 1; a chain past chat.MaxAgentDepth is
// refused before anything else is asked, and a member is admitted
// uncapped.
func TestDepthDecidesBeforeTheGrant(t *testing.T) {
	agent := uuid.NewV7()
	s := admission.New(admission.Ports{Store: hops{agent: {2, 3}}})
	got, err := s.MessageDepth(t.Context(), agent, true, uuid.NewV7())
	if err != nil || got != 3 {
		t.Errorf("an agent's message: %d, %v", got, err)
	}
	got, err = s.MessageDepth(t.Context(), agent, false, uuid.NewV7())
	if err != nil || got != 0 {
		t.Errorf("a person's message: %d, %v", got, err)
	}
	adm, err := s.Admit(t.Context(), admission.Ask{Depth: chat.MaxAgentDepth})
	if err != nil || adm.Refused != admission.RefusedTooDeep {
		t.Errorf("too deep: %+v, %v", adm, err)
	}
	member := admission.Ask{Runtime: runtime.Hosted, AgentMember: true}
	adm, err = s.Admit(t.Context(), member)
	if err != nil || !adm.Admitted() || !adm.Member || adm.Hops != 1 {
		t.Errorf("a member: %+v, %v", adm, err)
	}
}

// A refusal for a module switched off closes the reply as
// agentUnreachable; any other as refused.
func TestARefusalClosesAsItsReason(t *testing.T) {
	if got := admission.RefusedModuleOff.Outcome(); got != calllog.OutcomeAgentUnreachable {
		t.Errorf("a module off: %s", got)
	}
	if got := admission.RefusedGuest.Outcome(); got != calllog.OutcomeRefused {
		t.Errorf("a guest: %s", got)
	}
}

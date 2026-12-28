// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// parties are what the service accounts are.
type parties map[uuid.UUID]identity.Party

func (p parties) DescribeServices(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	out := map[uuid.UUID]identity.Described{}
	for _, id := range ids {
		if party, ok := p[id]; ok {
			out[id] = identity.Described{Party: party}
		}
	}
	return out, nil
}

// An agent step names an agent that runs outside, which nobody pays for;
// a service account that is no agent, as a workflow's own, or one that is
// disabled is no agent to ask, and a channel's upkeep asks none outside.
func TestAnAgentStepNamesAnAgentThatRunsOutside(t *testing.T) {
	outside, own, off := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	w := newWorld(t, func(w world, p *workflows.Ports) {
		for _, id := range []uuid.UUID{outside, own, off} {
			w.accounts.kinds[id] = identity.KindService
		}
		accounts := w.accounts
		accounts.active = append(slices.Clone(accounts.active), outside, own)
		p.Accounts = accounts
		p.Agents = parties{outside: identity.PartyAgent, own: identity.PartyWorkflow, off: identity.PartyAgent}
	})
	for id, ok := range map[uuid.UUID]bool{outside: true, own: false, off: false} {
		def := strings.ReplaceAll(w.welcome(), w.bot.String(), id.String())
		got, err := w.s.Validate(w.as(w.owner), w.request(def))
		if err != nil {
			t.Fatal(err)
		}
		if (len(got.Problems) == 0) != ok || !ok && got.Problems[0].Path != "/definition/steps/0/agentId" {
			t.Errorf("problems %+v; want none: %t", got.Problems, ok)
		}
		builtIn := w.request(def)
		builtIn.BuiltIn = workflows.BuiltInUpkeep
		if got, err = w.s.Validate(w.as(w.owner), builtIn); err != nil {
			t.Fatal(err)
		}
		if len(got.Problems) == 0 || got.Problems[0].Path != "/definition/steps/0/agentId" {
			t.Errorf("an upkeep's problems %+v; want no agent outside", got.Problems)
		}
		if len(got.Payers) != 0 {
			t.Errorf("payers %+v; want none for an agent that runs outside", got.Payers)
		}
	}
}

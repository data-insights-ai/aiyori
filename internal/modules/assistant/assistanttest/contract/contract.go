// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package contract is what every store of the assistant module's ports
// holds: assistanttest's fakes in their unit test and the postgres
// stores in their integration test, so a fake cannot drift from the real
// store. A sub-package of assistanttest, whose fakes it does not import.
package contract

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Stores are the module's stores on one empty database, as the fakes and
// the postgres stores both give them.
type Stores struct {
	Assistants    assistant.Store
	Runs          Runs
	Grants        Grants
	Previews      Previews
	Skills        skills.Store
	Proposals     proposals.Store
	Billing       billing.Store
	Hooks         hooks.Store
	TrustUses     runs.TrustUses
	Confirmations Confirmations
	Feedback      Feedback
	EventRules    rules.Store
	Tasks         tasks.Store
	Summaries     summaries.Summaries
	Workspaces    workfiles.Store
	Sandboxes     SandboxRuns
}

// cases are a part's contract: each case runs on empty stores.
type cases []struct {
	name string
	run  func(t *testing.T, s Stores)
}

// Run runs every part's contract; open returns empty stores.
func Run(t *testing.T, open func(t *testing.T) Stores) {
	for _, part := range []struct {
		name  string
		cases cases
	}{
		{"assistants", assistantsCases},
		{"runs", runsCases},
		{"grants", grantsCases},
		{"previews", previewsCases},
		{"skills", skillsCases},
		{"proposals", proposalsCases},
		{"billing", billingCases},
		{"hooks", hooksCases},
		{"confirmations", confirmationsCases},
		{"ratings", ratingsCases},
		{"versions", versionsCases},
		{"evaluations", evaluationsCases},
		{"event rules", eventRulesCases},
		{"tasks", tasksCases},
		{"summaries", summariesCases},
		{"workspaces", workspacesCases},
		{"sandbox runs", sandboxCases},
	} {
		t.Run(part.name, func(t *testing.T) {
			for _, c := range part.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, open(t)) })
			}
		})
	}
}

// at is a time the database keeps exactly: microseconds, UTC.
func at(minute int) time.Time { return time.Date(2026, 12, 1, 9, minute, 0, 0, time.UTC) }

// must returns v, failing the test on err.
func must[T any](v T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// must2 returns a and b, failing the test on err.
func must2[A, B any](a A, b B, err error) func(t *testing.T) (A, B) {
	return func(t *testing.T) (A, B) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	}
}

// sameIDs says whether a and b hold the same ids in any order.
func sameIDs(a, b []uuid.UUID) bool {
	return slices.Equal(sorted(a...), sorted(b...))
}

// sorted returns the ids in id order.
func sorted(ids ...uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return out
}

// equalIDs says whether got holds want in that order.
func equalIDs(got []uuid.UUID, want ...uuid.UUID) bool { return slices.Equal(got, want) }

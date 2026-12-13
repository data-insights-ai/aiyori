// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// On a demo instance anyone may spend the configured key, so it has a
// monthly limit there (DEMO_AI_LIMIT); elsewhere it has none.
func TestTheConfiguredKeyStopsAtItsMonthlyLimit(t *testing.T) {
	w := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured", MonthlyLimit: new(billing.Micros(1_000_000))})
	c, problem := w.charge(w.bill(runs.TriggerMention, "anthropic"))
	if problem != "" || c.Secret != "configured" {
		t.Fatalf("fallback %+v %s", c, problem)
	}
	w.paid(c, 1)
	if _, problem := w.charge(w.bill(runs.TriggerMention, "anthropic")); problem != chat.ProblemOrganizationLimit {
		t.Errorf("at the limit: %s", problem)
	}
	unlimited := newWorld(t, &billing.Fallback{Provider: "anthropic", Secret: "configured"})
	c, _ = unlimited.charge(unlimited.bill(runs.TriggerMention, "anthropic"))
	unlimited.paid(c, 100)
	if _, problem := unlimited.charge(unlimited.bill(runs.TriggerMention, "anthropic")); problem != "" {
		t.Errorf("a limit without DEMO_AI_LIMIT: %s", problem)
	}
}

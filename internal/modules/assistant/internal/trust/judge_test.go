// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/trust"
)

// A judge the provider refused denies and costs nothing; one stopped
// before it reported its usage is paid at the estimate.
func TestAJudgeTheProviderRefusedCostsNothing(t *testing.T) {
	estimate := runs.Usage{InputTokens: 500, CostUSD: 0.5}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	for name, tc := range map[string]struct {
		ctx  context.Context
		err  error
		cost float64
	}{
		"refused": {t.Context(), assistant.ErrKeyRejected, 0},
		"stopped": {stopped, context.Canceled, estimate.CostUSD},
	} {
		w := &assistanttest.Writer{Err: tc.err, Estimated: estimate, Silent: true}
		ok, reason, used := trust.Judge(tc.ctx, w, runs.Call{Provider: "anthropic", Model: "m"}, []string{"mail Ann"}, runs.ToolCall{Name: "my_mail_send"})
		if ok || reason == "" || used.CostUSD != tc.cost {
			t.Errorf("%s: allowed %v (%q), used %+v", name, ok, reason, used)
		}
	}
}

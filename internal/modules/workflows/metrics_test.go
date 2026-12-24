// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Each reason the engine pauses for starts at 0: increase(), which
// WorkflowsPausing alerts on, does not count a series' first value.
func TestEveryPauseReasonStartsAtZero(t *testing.T) {
	workflows.Measures()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, f := range families {
		if f.GetName() != "aiyori_workflow_pauses_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			reasons = append(reasons, m.GetLabel()[0].GetValue())
		}
	}
	for _, want := range []string{
		workflows.PauseFailures, workflows.ErrorOwnerLost, workflows.ErrorPlaceLost, workflows.ErrorFormDeleted, workflows.ErrorAccountLost,
		workflows.ErrorAgentLost, workflows.ErrorAgentLimit, workflows.ErrorNotAllowed,
	} {
		if !slices.Contains(reasons, want) {
			t.Errorf("the pauses for %s have no series before the first one; there are %v", want, reasons)
		}
	}
}

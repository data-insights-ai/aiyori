// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi/tools"
)

// Every task tool is offered for the contract, with the operations it calls.
func TestToolNeedsNamesEveryTaskTool(t *testing.T) {
	needs := httpapi.ToolNeeds(catalog(t), tools.All(acmeTools))
	if !slices.Contains(needs["send_message"], "postMessage") {
		t.Errorf("send_message needs %v", needs["send_message"])
	}
	if n, ok := needs["call_api"]; !ok || len(n) != 0 {
		t.Errorf("call_api: %v, %v", n, ok)
	}
}

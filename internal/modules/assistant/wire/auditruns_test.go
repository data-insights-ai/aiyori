// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// grantOf is the api's grant of every run it is asked for.
type grantOf runs.ToolGrant

func (g grantOf) ToolGrant(context.Context, uuid.UUID) (runs.ToolGrant, error) {
	return runs.ToolGrant(g), nil
}

// A task the work role wrote, which the api woke, names nobody who asked
// in the audit log; one the person set through the API names them.
func TestAWokenRunNamesWhoAskedOnlyForATaskThePersonSet(t *testing.T) {
	ada, setBy := uuid.NewV7(), uuid.NewV7()
	forged, err := auditRuns{grantOf{RequestedBy: ada, Woken: true, WokenFrom: setBy}}.RunOf(t.Context(), uuid.NewV7())
	if err != nil || !forged.Woken || forged.WokenFrom != setBy {
		t.Errorf("the work role's task: %+v, %v", forged, err)
	}
	set, err := auditRuns{grantOf{RequestedBy: ada, Woken: true, PersonSet: true}}.RunOf(t.Context(), uuid.NewV7())
	if err != nil || set.Woken || set.Asker != ada {
		t.Errorf("Ada's own task: %+v, %v", set, err)
	}
}

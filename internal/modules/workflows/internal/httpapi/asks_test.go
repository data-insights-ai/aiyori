// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// A version whose calls wait is listed with its workflow, never decided
// through the proposals: accepting or rejecting it is a conflict that
// points to confirmWorkflow in a browser session.
func TestACallConfirmationIsDecidedOnlyWithConfirmWorkflow(t *testing.T) {
	u := workflows.Unconfirmed{ID: uuid.NewV7(), WorkflowID: uuid.NewV7(), Version: 3, AccountID: uuid.NewV7(), Name: "Tickets"}
	p := callConfirmWaiting(u)
	details, ok := p.Details.(api.WorkflowCallConfirmation)
	if p.Kind != waiting.KindCallConfirm || p.Decidable || !ok || details.Name != "Tickets" || details.Version != 3 {
		t.Fatalf("proposal %+v", p)
	}
	src := Proposals{}
	_, err := src.Accept(t.Context(), p, nil)
	if !errors.Is(err, workflows.ErrConflict) || !strings.Contains(err.Error(), "confirmWorkflow") {
		t.Errorf("accept: %v", err)
	}
	err = src.Reject(t.Context(), p)
	if !errors.Is(err, workflows.ErrConflict) || !strings.Contains(err.Error(), "confirmWorkflow") {
		t.Errorf("reject: %v", err)
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// Without a channel an admin pages through the workspace's workflows,
// each with why the engine paused it.
func TestAnAdminPagesThroughTheWorkspacesWorkflows(t *testing.T) {
	store := &workflowstest.Store{}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	var ids []uuid.UUID
	for _, name := range []string{"Standup", "Triage"} {
		w := workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: uuid.NewV7(), Name: name, Version: 1,
			Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
			CreatedAt:  at, UpdatedAt: at, PausedReason: workflows.PauseFailures,
		}
		if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	h := NewHandlers(workflows.NewService(workflows.Ports{Store: store, Chat: ownedChannel{}}), nil)
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	limit := 1
	answer, err := h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Limit: &limit}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	page := answer.(api.ListWorkflows200JSONResponse)
	if len(page.Items) != 1 || uuid.UUID(page.Items[0].Id) != ids[0] || page.NextCursor == nil || *page.NextCursor != ids[0].String() ||
		page.Items[0].PausedReason == nil || *page.Items[0].PausedReason != workflows.PauseFailures {
		t.Errorf("the first page: %+v", page)
	}
}

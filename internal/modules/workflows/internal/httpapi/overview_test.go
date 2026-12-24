// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// A workspace workflow says how many channels it paused in; one paused in
// none says nothing.
func TestAWorkspaceWorkflowSaysWhereItPaused(t *testing.T) {
	w := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, Definition: []byte(`{"trigger":{"kind":"member"},"steps":[]}`)}
	none, err := toWorkflow(w)
	if err != nil || none.PausedChannels != nil {
		t.Errorf("paused nowhere: %v %v", none.PausedChannels, err)
	}
	w.PausedChannels = 2
	two, err := toWorkflow(w)
	if err != nil || two.PausedChannels == nil || *two.PausedChannels != 2 {
		t.Errorf("paused in two: %v %v", two.PausedChannels, err)
	}
}

// With a scope the overview lists one of them alone: every workspace
// workflow with the channels it paused in, or the channels' workflows.
func TestAnAdminListsTheWorkspaceWorkflowsApart(t *testing.T) {
	store := &workflowstest.Store{}
	def := []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	space := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), Name: "Report", Version: 1, Definition: def}
	own := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: uuid.NewV7(), Name: "Standup", Version: 1, Definition: def}
	for _, w := range []workflows.Workflow{space, own} {
		if err := store.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.PauseIn(t.Context(), space.ID, uuid.NewV7(), workflows.PauseFailures, time.Now(), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	kek, err := kekstatic.NewKEK("test", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlers(workflows.NewService(workflows.Ports{Store: store, Chat: ownedChannel{}, Cursors: envelope.NewBox(kek, "test")}), nil, nil)
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	list := func(scope api.WorkflowScope) api.ListWorkflows200JSONResponse {
		t.Helper()
		answer, err := h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Scope: &scope}})
		if err != nil {
			t.Fatal(err)
		}
		apitest.Answer(t, answer)
		return answer.(api.ListWorkflows200JSONResponse)
	}
	spaces := list(api.WorkflowScopeWorkspace)
	if len(spaces.Items) != 1 || uuid.UUID(spaces.Items[0].Id) != space.ID || spaces.NextCursor != nil ||
		spaces.Items[0].PausedChannels == nil || *spaces.Items[0].PausedChannels != 1 {
		t.Errorf("the workspace workflows: %+v", spaces)
	}
	if channels := list(api.WorkflowScopeChannel); len(channels.Items) != 1 || uuid.UUID(channels.Items[0].Id) != own.ID {
		t.Errorf("the channels' workflows: %+v", channels)
	}
}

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
	kek, err := kekstatic.NewKEK("test", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ports := workflows.Ports{Store: store, Chat: ownedChannel{}, Cursors: envelope.NewBox(kek, "test")}
	h := NewHandlers(workflows.NewService(ports), nil, nil)
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	limit := 1
	answer, err := h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Limit: &limit}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	page := answer.(api.ListWorkflows200JSONResponse)
	if len(page.Items) != 1 || uuid.UUID(page.Items[0].Id) != ids[0] || page.NextCursor == nil ||
		page.Items[0].PausedReason == nil || *page.Items[0].PausedReason != workflows.PauseFailures {
		t.Fatalf("the first page: %+v", page)
	}
	answer, err = h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Limit: &limit, Cursor: page.NextCursor}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	page = answer.(api.ListWorkflows200JSONResponse)
	if len(page.Items) != 1 || uuid.UUID(page.Items[0].Id) != ids[1] {
		t.Errorf("the page after its cursor: %+v", page)
	}
	bad := ids[0].String()
	refused, err := h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Cursor: &bad}})
	apitest.Answer(t, refused)
	if !errors.Is(err, workflows.ErrInvalidInput) {
		t.Errorf("an id as the cursor: %v", err)
	}
}

// An admin sees where a workspace workflow paused alone and resumes it
// in one of those channels, which answers it as it stands there.
func TestAnAdminResumesAWorkspaceWorkflowInAChannel(t *testing.T) {
	store := &workflowstest.Store{}
	def := []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	space := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: uuid.NewV7(), Name: "Report", Version: 1, Enabled: true, Definition: def,
	}
	if err := store.Insert(t.Context(), space, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	here := uuid.NewV7()
	if _, err := store.PauseIn(t.Context(), space.ID, here, workflows.PauseFailures, time.Now(), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	kek, err := kekstatic.NewKEK("test", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlers(workflows.NewService(workflows.Ports{
		Store: store, Chat: ownedChannel{}, Audit: &audittest.Recorder{}, Cursors: envelope.NewBox(kek, "test"),
	}), nil, nil)
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	scope := api.WorkflowScopeWorkspace
	listed, err := h.ListWorkflows(admin, api.ListWorkflowsRequestObject{Params: api.ListWorkflowsParams{Scope: &scope}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, listed)
	items := listed.(api.ListWorkflows200JSONResponse).Items
	if len(items) != 1 || items[0].Pauses == nil || len(*items[0].Pauses) != 1 || uuid.UUID((*items[0].Pauses)[0].ChannelId) != here {
		t.Fatalf("pauses: %+v", items)
	}
	answer, err := h.ResumeWorkflow(admin, api.ResumeWorkflowRequestObject{
		WorkflowId: api.WorkflowId(space.ID), Body: &api.ResumeWorkflowJSONRequestBody{ChannelId: api.WorkflowId(here)},
	})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	got := answer.(api.ResumeWorkflow200JSONResponse)
	if got.ChannelId == nil || uuid.UUID(*got.ChannelId) != here || !got.Enabled || got.Pauses != nil {
		t.Errorf("resumed: %+v", got)
	}
}

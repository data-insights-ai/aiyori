// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"log/slog"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// workflowTools list a channel's workflows and start one by its command,
// through listWorkflows and startWorkflowRun: the same checks as over
// REST, a key limited to channels included (docs/explanation/workflows.md, "API and MCP").
func workflowTools(o *ops, logger *slog.Logger) []httpapi.TaskTool {
	return []httpapi.TaskTool{
		{Name: "list_workflows", Register: httpapi.Handler(logger, o.listWorkflows),
			Offer:       withMay(withNeeds(titled(read, "List a channel's workflows"), "listWorkflows", "listMyChannels"), lookupOps...),
			Description: "The workflows of a channel the caller reads: id, name, whether it is enabled, its trigger kind and whether the caller may change it."},
		{Name: "start_workflow", Register: httpapi.Handler(logger, o.startWorkflow),
			Offer: withNeeds(httpapi.Offer{Title: "Start a workflow"}, "startWorkflowRun"),
			Description: "Start an enabled workflow whose trigger is a command, as its command would, with an optional text; " +
				"the caller must be allowed to post in its channel. Answers the run's id and state."},
	}
}

type workflowsIn struct {
	Conversation string `json:"conversation" jsonschema:"required,#channel or an id"`
}

type workflowOut struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Trigger    string `json:"trigger"`
	Manageable bool   `json:"manageable,omitempty"`
}

type workflowsOut struct {
	Conversation string        `json:"conversation"`
	Workflows    []workflowOut `json:"workflows"`
}

func (o *ops) listWorkflows(ctx context.Context, in workflowsIn) (workflowsOut, error) {
	l := newLookup(ctx, o)
	c, err := l.conversation(in.Conversation, false)
	if err != nil {
		return workflowsOut{}, err
	}
	page, err := fetch[api.WorkflowList](ctx, o, "listWorkflows", map[string]any{"channelId": c.Id.String()})
	if err != nil {
		return workflowsOut{}, err
	}
	out := workflowsOut{Conversation: l.label(c), Workflows: make([]workflowOut, len(page.Items))}
	for i, w := range page.Items {
		out.Workflows[i] = workflowOut{ID: w.Id.String(), Name: w.Name, Enabled: w.Enabled, Trigger: w.Definition.Trigger.Kind, Manageable: w.Manageable}
	}
	return out, nil
}

type startWorkflowIn struct {
	Workflow       string `json:"workflow" jsonschema:"required,The workflow's id, as list_workflows gives it"`
	Text           string `json:"text,omitempty" jsonschema:"max=4000,The command's text the workflow reads as trigger.text"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of this call safe: the same key and input within 24 hours do it once and answer as the first time"`
}

type startedWorkflowOut struct {
	Run   string `json:"run"`
	State string `json:"state"`
}

func (o *ops) startWorkflow(ctx context.Context, in startWorkflowIn) (startedWorkflowOut, error) {
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	body := map[string]any{}
	if in.Text != "" {
		body["text"] = in.Text
	}
	r, err := fetch[api.WorkflowRun](ctx, o, "startWorkflowRun", map[string]any{"workflowId": in.Workflow, "body": body})
	if err != nil {
		return startedWorkflowOut{}, err
	}
	return startedWorkflowOut{Run: r.Id.String(), State: string(r.State)}, nil
}

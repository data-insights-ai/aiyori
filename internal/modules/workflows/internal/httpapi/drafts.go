// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/proposing"
)

// MCPTools are the module's tools for a key (module.MCPTool):
// propose_workflow, which creates a draft for the key's person.
func MCPTools() []module.MCPTool {
	return []module.MCPTool{{
		AssistantTool: proposing.ForClient(), Title: "Propose a workflow",
		Operation: "createWorkflow", Answer: api.Workflow{},
		Arguments: func(in map[string]any) map[string]any {
			in["draft"] = true
			return map[string]any{"body": in}
		},
	}}
}

// created creates in, or stores it as the caller's draft.
func (h *Handlers) created(ctx context.Context, in workflows.Request, draft bool) (workflows.Workflow, error) {
	if draft {
		return h.service.Propose(ctx, in, workflows.Proposed{})
	}
	return h.service.Create(ctx, in)
}

// toProposal is what a draft says beside the workflow; absent for a
// workflow.
func toProposal(p *workflows.Proposal) *api.WorkflowProposal {
	if p == nil {
		return nil
	}
	out := &api.WorkflowProposal{
		ProposedBy: optionalID(p.By), ProposedAt: p.At, ExpiresAt: p.ExpiresAt(), ForeignInput: make([]api.WorkflowForeignInput, len(p.Foreign)),
	}
	for i, f := range p.Foreign {
		in := api.WorkflowForeignInput{Value: f.Value, Paths: f.Paths, From: make([]api.WorkflowInputOrigin, len(f.From))}
		for j, o := range f.From {
			in.From[j].Kind = api.WorkflowInputOriginKind(o.Kind)
			if id, err := uuid.Parse(o.ID); err == nil {
				in.From[j].MessageId = optionalID(id)
			}
		}
		out.ForeignInput[i] = in
	}
	return out
}

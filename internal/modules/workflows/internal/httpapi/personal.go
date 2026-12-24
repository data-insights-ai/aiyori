// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// Personal is the module's part of the personal data (ADR 0016): the
// workflows a person owns (their own with their steps), the versions they
// wrote and the runs that name them or are their own workflows' in their
// export; on erasure their own workflows go with their runs, the
// channels' stay with their channels, paused and without owner, and they, the versions and the
// runs name the person no more; the data of ended runs follows their
// channel's retention. It is StageActing: a workflow acts in its
// owner's name, so it stops before chat erases them.
func Personal(s *workflows.Service, r *runs.Service) module.Personal {
	return module.Personal{
		Stage:  module.StageActing,
		Erase:  func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Retain: r.Retain,
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			data, err := s.PersonalData(ctx, me)
			if err != nil {
				return nil, err
			}
			owned := make([]api.ExportedWorkflow, len(data.Workflows))
			for i, wf := range data.Workflows {
				if owned[i], err = exportedWorkflow(wf); err != nil {
					return nil, err
				}
			}
			named, err := r.Of(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("workflows", module.All(owned, func(e api.ExportedWorkflow) api.ExportedWorkflow { return e }))
				w.Items("workflowVersions", module.All(data.Versions, exportedVersion))
				w.Items("workflowRuns", module.All(named, func(run workflows.Run) api.ExportedWorkflowRun { return exportedRun(run, me) }))
			}, err
		},
	}
}

func exportedVersion(v workflows.WrittenVersion) api.ExportedWorkflowVersion {
	return api.ExportedWorkflowVersion{WorkflowId: types.UUID(v.WorkflowID), Version: v.Number, CreatedAt: v.CreatedAt}
}

// exportedWorkflow is a workflow the person owns; their own (scope person)
// and a draft proposed to them with its trigger and steps, which are theirs.
func exportedWorkflow(w workflows.Workflow) (api.ExportedWorkflow, error) {
	scope := api.WorkflowScope(w.Scope)
	out := api.ExportedWorkflow{Id: types.UUID(w.ID), ChannelId: optionalID(w.ChannelID), Scope: &scope, Name: w.Name, CreatedAt: w.CreatedAt}
	if !w.Personal() && w.Proposal == nil {
		return out, nil
	}
	def, err := toDefinition(w.Definition)
	out.Definition = &def
	out.Draft = optionalTrue(w.Proposal != nil)
	return out, err
}

// exportedRun is a run as it names me: how, and what I typed that
// started it, never what anyone else wrote; a run of my own workflow as
// its owner.
func exportedRun(r workflows.Run, me uuid.UUID) api.ExportedWorkflowRun {
	out := api.ExportedWorkflowRun{
		Id: types.UUID(r.ID), WorkflowId: types.UUID(r.WorkflowID), Trigger: api.ExportedWorkflowRunTrigger(r.Trigger),
		As: []api.ExportedWorkflowRunAs{}, CreatedAt: r.CreatedAt,
	}
	id := me.String()
	if r.StartedBy == me || r.Data["trigger.person"] == id {
		out.As = append(out.As, "starter")
	}
	if r.Data["trigger.author"] == id {
		out.As = append(out.As, "author")
	}
	if r.Data["trigger.member"] == id {
		out.As = append(out.As, "member")
	}
	if r.PersonID == me || r.Data["trigger.owner"] == id {
		out.As = append(out.As, "owner")
	}
	if r.Involves(me) {
		out.As = append(out.As, "involved")
	}
	words := r.Typed(me)
	if words.Text != "" {
		out.Text = &words.Text
	}
	if words.Options != "" {
		out.Options = &words.Options
	}
	if words.Answers != nil {
		out.Answers = &words.Answers
	}
	return out
}

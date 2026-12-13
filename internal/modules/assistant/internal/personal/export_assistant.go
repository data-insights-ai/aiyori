// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

func assistantVersion(v AssistantVersion) api.ExportedAssistantVersion {
	return api.ExportedAssistantVersion{
		AssistantId: types.UUID(v.AssistantID), Version: v.Version, Provider: v.Provider, Model: v.Model,
		Instructions: v.Instructions, Browser: v.Browser, Workspace: v.Workspace, Web: v.Web, CreatedAt: v.CreatedAt.UTC(),
	}
}

func evaluationSet(s EvaluationSet) api.EvaluationSet {
	return api.EvaluationSet{
		Id: types.UUID(s.ID), AssistantId: types.UUID(s.AssistantID), Name: s.Name, Questions: s.Questions,
		CreatedAt: s.CreatedAt.UTC(), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

// evaluation is an evaluation of the person's own assistant with each
// side's cost summed from its answers.
func evaluation(e Evaluation) api.Evaluation {
	out := api.Evaluation{
		Id: types.UUID(e.ID), AssistantId: types.UUID(e.AssistantID), SetId: optional(e.SetID), SetName: e.SetName,
		Questions: e.Questions, State: api.EvaluationState(e.State), CreatedAt: e.CreatedAt.UTC(), FinishedAt: e.FinishedAt,
		Sides: make([]api.EvaluationSide, len(e.Sides)), Answers: make([]api.EvaluationAnswer, len(e.Answers)),
	}
	for i, a := range e.Answers {
		out.Answers[i] = evaluationAnswer(a)
		if a.Side >= 0 && a.Side < len(out.Sides) {
			out.Sides[a.Side].CostUsd += a.CostUSD
		}
	}
	for i, s := range e.Sides {
		side := &out.Sides[i]
		side.Provider, side.Model, side.Instructions = s.Provider, s.Model, s.Instructions
		if s.Version > 0 {
			side.Version = &s.Version
		}
	}
	return out
}

func evaluationAnswer(a EvaluationAnswer) api.EvaluationAnswer {
	out := api.EvaluationAnswer{
		Question: a.Question, Side: a.Side, Markdown: a.Text, State: api.EvaluationAnswerState(a.State),
		InputTokens: a.InputTokens, OutputTokens: a.OutputTokens, CostUsd: a.CostUSD,
	}
	if a.Problem != "" {
		out.Problem = new(api.EvaluationAnswerProblem(a.Problem))
	}
	return out
}

func evaluationStart(at time.Time) time.Time { return at.UTC() }

func run(r runs.Run) api.ExportedRun {
	return api.ExportedRun{
		StartedAt: r.StartedAt, AssistantId: types.UUID(r.AssistantID), Trigger: api.ExportedRunTrigger(r.Trigger), ChannelId: optional(r.ChannelID),
		Model:       r.Usage.Model,
		InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens, CacheReadTokens: r.Usage.CacheReadTokens,
		CacheWriteTokens: r.Usage.CacheWriteTokens, CostUsd: r.Usage.CostUSD,
	}
}
func answerRating(r AnswerRating) api.AnswerRating {
	out := api.AnswerRating{AnswerId: types.UUID(r.AnswerID), AssistantId: types.UUID(r.AssistantID), Helpful: r.Helpful, RatedAt: r.RatedAt.UTC()}
	if r.Version > 0 {
		out.Version = &r.Version
	}
	if r.Reason != "" {
		out.Reason = new(api.AnswerRatingReason(r.Reason))
	}
	return out
}
func optional(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

// workspaceFile is a workspace file a run the person asked for wrote
// last, with its text when it is text.
func workspaceFile(f workfiles.ExportedFile) api.ExportedWorkspaceFile {
	out := api.ExportedWorkspaceFile{
		ChannelId: types.UUID(f.ChannelID), ThreadRootId: optional(f.ThreadRootID), Path: f.Path, Size: f.Size, UpdatedAt: f.UpdatedAt.UTC(),
	}
	if f.Text != "" {
		out.Text = &f.Text
	}
	return out
}

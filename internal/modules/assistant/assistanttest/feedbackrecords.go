// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// VersionsOf implements feedback.History.
func (f *Feedback) VersionsOf(_ context.Context, assistantIDs []uuid.UUID) ([]feedback.SavedVersion, error) {
	var out []feedback.SavedVersion
	for _, id := range assistantIDs {
		versions := f.store.Versions(id)
		slices.Reverse(versions)
		for _, v := range versions {
			s := f.store.Saved(id, v)
			out = append(out, feedback.SavedVersion{
				AssistantID: id, Version: v, Provider: s.Provider, Model: s.Model, Instructions: s.Instructions,
				Browser: s.Browser, Workspace: s.Workspace, Web: s.Web, CreatedAt: s.UpdatedAt,
			})
		}
	}
	return out, nil
}

// EvaluationSetsOf implements feedback.History.
func (f *Feedback) EvaluationSetsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]feedback.EvaluationSet, error) {
	var out []feedback.EvaluationSet
	for _, id := range assistantIDs {
		sets, _ := f.EvaluationSets(ctx, id)
		out = append(out, sets...)
	}
	return out, nil
}

// EvaluationsOf implements feedback.History.
func (f *Feedback) EvaluationsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]feedback.Evaluation, error) {
	var out []feedback.Evaluation
	for _, e := range f.byAssistants(assistantIDs) {
		full, err := f.Evaluation(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, full)
	}
	return out, nil
}

func (f *Feedback) byAssistants(assistantIDs []uuid.UUID) []feedback.Evaluation {
	defer f.lock()()
	var out []feedback.Evaluation
	for _, e := range f.evaluations {
		if slices.Contains(assistantIDs, e.AssistantID) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b feedback.Evaluation) int { return a.ID.Compare(b.ID) })
	return out
}

// DeleteAssistantFeedback implements feedback.History.
func (f *Feedback) DeleteAssistantFeedback(_ context.Context, assistantIDs []uuid.UUID) error {
	defer f.lock()()
	maps.DeleteFunc(f.sets, func(_ uuid.UUID, s feedback.EvaluationSet) bool { return slices.Contains(assistantIDs, s.AssistantID) })
	maps.DeleteFunc(f.evaluations, func(_ uuid.UUID, e feedback.Evaluation) bool { return slices.Contains(assistantIDs, e.AssistantID) })
	for _, id := range assistantIDs {
		f.store.DropOlderVersions(id)
	}
	return nil
}

// ExpireEvaluations implements feedback.History.
func (f *Feedback) ExpireEvaluations(_ context.Context, before time.Time, limit int) (int, error) {
	defer f.lock()()
	n := 0
	for id, e := range f.evaluations {
		if n < limit && e.FinishedAt != nil && e.FinishedAt.Before(before) {
			delete(f.evaluations, id)
			delete(f.answerRuns, id)
			n++
		}
	}
	return n, nil
}

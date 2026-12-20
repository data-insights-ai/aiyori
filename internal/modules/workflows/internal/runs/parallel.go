// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// parallel starts the step's branches, each a position of the run at its
// first step, and holds the run's own position there until they join: all
// of them ended, any one, or n (ADR 0037, "Steps"). The join cancels the
// branches still open, with the branches inside them, and closes their
// forms; it gives the numbers of the branches that ended, from one.
func (s *Service) parallel(ctx context.Context, a act) (outcome, error) {
	branches := a.prog.Branches(a.step.Path)
	if len(branches) == 0 {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if _, started := a.r.Data[workflows.BranchKey(branches[0])]; !started {
		values := make(map[string]string, len(branches))
		for _, b := range branches {
			values[workflows.BranchKey(b)] = a.prog.FirstOf(b)
		}
		return outcome{values: values, hold: true, spawned: true}, nil
	}
	var ended []string
	for i, b := range branches {
		if a.r.Data[workflows.BranchKey(b)] == workflows.BranchEnded {
			ended = append(ended, strconv.Itoa(i+1))
		}
	}
	if !engine.Joined(a.step.Fields, len(ended), len(branches)) {
		return outcome{hold: true}, nil
	}
	canceled, err := s.cancelBranches(ctx, a)
	if err != nil {
		return outcome{}, err
	}
	key := "steps." + a.step.ID + "."
	return outcome{
		values:  map[string]string{key + "ended": strings.Join(ended, ","), key + "endedCount": strconv.Itoa(len(ended))},
		ended:   canceled,
		dropped: branchKeys(a.r.Data, a.step.Path+"/branches/"),
	}, nil
}

// branchKeys are the names of the run's data that keep a branch at or
// below prefix.
func branchKeys(data map[string]string, prefix string) []string {
	var out []string
	for key := range data {
		if b, ok := workflows.BranchOfKey(key); ok && strings.HasPrefix(b, prefix) {
			out = append(out, key)
		}
	}
	return out
}

// cancelBranches ends the steps still running in the parallel step's
// open branches as skipped: an ask's or a poll's buttons close, an
// assistant's answer is canceled. What they did before stays.
func (s *Service) cancelBranches(ctx context.Context, a act) ([]workflows.StepRun, error) {
	inside := a.step.Path + "/branches/"
	steps, err := s.p.Store.RunSteps(ctx, a.r.ID)
	if err != nil {
		return nil, err
	}
	var out []workflows.StepRun
	for _, st := range steps {
		if st.State != workflows.StepRunning || !strings.HasPrefix(st.Path, inside) || !a.r.At(st.Path) {
			continue
		}
		if err := s.closeForm(ctx, a, st); err != nil {
			return nil, err
		}
		st.State, st.EndedAt = workflows.StepSkipped, a.now
		out = append(out, st)
	}
	return out, nil
}

// closeForm closes what a canceled step waits on, as the workflow's
// account, which posted it; one the account may no longer close is left.
func (s *Service) closeForm(ctx context.Context, a act, st workflows.StepRun) error {
	switch st.Kind {
	case "agent":
		return s.cancelAsked(ctx, a.w, a.r.ID, st)
	case "ask", "poll":
		p, failed, err := s.principal(ctx, a.w.AccountID)
		if err != nil || failed != nil {
			return err
		}
		_, err = s.p.Chat.UpdateInteraction(identity.WithPrincipal(ctx, p), st.EffectID, chat.InteractionChange{Close: true})
		if err != nil && !refused(err) {
			return err
		}
	}
	return nil
}

// closeBranches closes the forms of the steps still open in other
// branches when a step ends the whole run, as a join would, and records
// them skipped; a run without open branches has none.
func (s *Service) closeBranches(ctx context.Context, j *job) error {
	if len(j.r.Positions()) < 2 {
		return nil
	}
	steps, err := s.p.Store.RunSteps(ctx, j.r.ID)
	if err != nil {
		return err
	}
	now := s.p.Now()
	for _, st := range steps {
		if st.State != workflows.StepRunning || !j.r.At(st.Path) || recorded(j.records, st.Path) {
			continue
		}
		if err := s.closeForm(ctx, act{w: j.w, r: j.r, now: now}, st); err != nil {
			return err
		}
		st.State, st.EndedAt = workflows.StepSkipped, now
		j.records = append(j.records, st)
	}
	return nil
}

func recorded(records []workflows.StepRun, path string) bool {
	return slices.ContainsFunc(records, func(r workflows.StepRun) bool { return r.Path == path })
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// What the round claims of the fake: waits that ended, overdue and idle
// runs, due schedules.

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// WakeRuns implements workflows.RunStore.
func (s *Store) WakeRuns(_ context.Context, now time.Time, limit int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for i, r := range s.runs {
		if n < limit && r.State == workflows.RunWaiting && !r.WaitUntil.After(now) && r.Deadline.After(now) {
			s.runs[i].State, s.runs[i].WaitUntil, s.runs[i].UpdatedAt = workflows.RunRunning, time.Time{}, now
			s.enqueued = append(s.enqueued, r.ID)
			n++
		}
	}
	return n, nil
}

// WakeStep implements workflows.RunStore.
func (s *Store) WakeStep(_ context.Context, effectID uuid.UUID, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.asks {
		if row.MessageID == effectID {
			effectID = cmp.Or(row.EffectID, effectID)
			break
		}
	}
	for i, r := range s.runs {
		open := r.State == workflows.RunWaiting || r.State == workflows.RunRunning
		if !open || !r.Deadline.After(now) || !s.current(r, effectID) {
			continue
		}
		changed := now
		if !changed.After(r.UpdatedAt) {
			changed = r.UpdatedAt.Add(time.Microsecond)
		}
		s.runs[i].State, s.runs[i].WaitUntil, s.runs[i].UpdatedAt = workflows.RunRunning, time.Time{}, changed
		s.enqueued = append(s.enqueued, r.ID)
		return true, nil
	}
	return false, nil
}

// current reports whether r's step at one of its positions has effectID
// and is still running.
func (s *Store) current(r workflows.Run, effectID uuid.UUID) bool {
	for _, st := range s.steps[r.ID] {
		if r.At(st.Path) && st.EffectID == effectID && st.State == workflows.StepRunning {
			return true
		}
	}
	return false
}

// RunAtStep implements workflows.RunStore.
func (s *Store) RunAtStep(_ context.Context, effectID uuid.UUID) (workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		if (r.State == workflows.RunWaiting || r.State == workflows.RunRunning) && s.current(r, effectID) {
			return cloneRun(r), nil
		}
	}
	return workflows.Run{}, workflows.ErrNotFound
}

// OverdueRuns implements workflows.RunStore.
func (s *Store) OverdueRuns(_ context.Context, now time.Time, limit int) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range s.runs {
		if len(out) < limit && !r.State.Ended() && !r.Deadline.After(now) {
			out = append(out, cloneRun(r))
		}
	}
	return out, nil
}

// RequeueIdle implements workflows.RunStore.
func (s *Store) RequeueIdle(_ context.Context, before time.Time, limit int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.runs {
		if n < limit && r.State == workflows.RunRunning && r.UpdatedAt.Before(before) && !slices.Contains(s.enqueued, r.ID) {
			s.enqueued = append(s.enqueued, r.ID)
			n++
		}
	}
	return n, nil
}

// FailedInARow implements workflows.RunStore.
func (s *Store) FailedInARow(_ context.Context, workflowID, channelID uuid.UUID, n int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ended []workflows.Run
	from := s.countsFrom(workflowID, channelID)
	for _, r := range s.runs {
		if r.WorkflowID == workflowID && r.ChannelID == channelID && r.State.Ended() && r.State != workflows.RunSkipped &&
			r.Error != workflows.ErrorAgentLimit && r.EndedAt.After(from) {
			ended = append(ended, r)
		}
	}
	slices.SortStableFunc(ended, func(a, b workflows.Run) int { return b.EndedAt.Compare(a.EndedAt) })
	count := 0
	for _, r := range ended[:min(n, len(ended))] {
		if r.State != workflows.RunFailed {
			break
		}
		count++
	}
	return count, nil
}

// DueSchedule implements workflows.RunStore.
func (s *Store) DueSchedule(_ context.Context, now time.Time, skip []uuid.UUID, fire workflows.Fire) (uuid.UUID, []workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.workflows {
		if !scheduled(w) || slices.Contains(skip, w.ID) {
			continue
		}
		sc, known := s.schedules[w.ID]
		if known && sc.version == w.Version && sc.due.After(now) {
			continue
		}
		current := known && sc.version == w.Version && !sc.due.Before(w.UpdatedAt)
		// fire reads the store (the channel's limits) and the fake's lock
		// is not reentrant, so it is let go while fire runs. The fake is
		// therefore not atomic across fire, unlike the database store,
		// which holds the workflow's lock: two rounds at once may both
		// fire the same time, and only insertRun's dedupe on the trigger
		// key keeps that to one run. A test of concurrent rounds needs the
		// database store.
		s.mu.Unlock()
		next, starts, err := fire(clone(w), sc.due, current)
		s.mu.Lock()
		if err != nil {
			return w.ID, nil, err
		}
		if s.schedules == nil {
			s.schedules = map[uuid.UUID]schedule{}
		}
		s.schedules[w.ID] = schedule{version: w.Version, due: next}
		var started []workflows.Run
		for _, st := range starts {
			r, added, err := s.insertRun(st.Run, st.Limits)
			if err != nil {
				return w.ID, started, err
			}
			if added {
				started = append(started, r)
			}
		}
		return w.ID, started, nil
	}
	return uuid.UUID{}, nil, nil
}

// scheduled reports whether w is a workflow that acts whose trigger is a
// schedule.
func scheduled(w workflows.Workflow) bool {
	var def struct {
		Trigger struct {
			Kind string `json:"kind"`
		} `json:"trigger"`
	}
	return w.Acts() && json.Unmarshal(w.Definition, &def) == nil && def.Trigger.Kind == "schedule"
}

// OpenRuns implements workflows.RunStore.
func (s *Store) OpenRuns(context.Context) (map[workflows.RunState]int, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	open := map[workflows.RunState]int{}
	var oldest time.Time
	for _, r := range s.runs {
		if r.State.Ended() {
			continue
		}
		open[r.State]++
		if r.State == workflows.RunRunning && (oldest.IsZero() || r.UpdatedAt.Before(oldest)) {
			oldest = r.UpdatedAt
		}
	}
	return open, oldest, nil
}

// ExpireRunData implements workflows.RunStore.
func (s *Store) ExpireRunData(ctx context.Context, e records.Expiry, held workflows.Holds, limit int) (int, error) {
	h, err := held(ctx)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	order := make([]int, 0, len(s.runs))
	for i, r := range s.runs {
		if expires(r, e) && !s.heldRun(r, h) {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int { return s.runs[a].EndedAt.Compare(s.runs[b].EndedAt) })
	n := min(limit, len(order))
	for _, i := range order[:n] {
		s.runs[i].Data = map[string]string{}
	}
	return n, nil
}

// expires reports whether r's data goes by e, unless a hold keeps it.
func expires(r workflows.Run, e records.Expiry) bool {
	return r.State.Ended() && r.EndedAt.Before(e.Before) && len(r.Data) > 0 &&
		(e.Channel == (uuid.UUID{}) || r.ChannelID == e.Channel)
}

// AbandonedSteps implements workflows.RunStore.
func (s *Store) AbandonedSteps(_ context.Context, kind string, workflowID uuid.UUID, limit int) ([]workflows.Abandoned, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Abandoned
	for _, r := range s.runs {
		if !r.State.Ended() || workflowID != (uuid.UUID{}) && r.WorkflowID != workflowID {
			continue
		}
		for _, st := range s.steps[r.ID] {
			if st.State == workflows.StepRunning && st.Kind == kind && len(out) < limit {
				out = append(out, workflows.Abandoned{
					RunID: r.ID, WorkflowID: r.WorkflowID, RunState: r.State, RunError: r.Error, Step: st, Workflow: s.anyWorkflow(r.WorkflowID),
				})
			}
		}
	}
	return out, nil
}

// SettleAbandoned implements workflows.RunStore: the store's lock is the
// workflow's and the run's, which a retry takes too.
func (s *Store) SettleAbandoned(ctx context.Context, ab workflows.Abandoned, end workflows.StepRun, cancel func(ctx context.Context) error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.runIndex(ab.RunID)
	if i < 0 || !s.runs[i].State.Ended() {
		return false, nil
	}
	for j, old := range s.steps[ab.RunID] {
		if old.Path != ab.Step.Path || old.State != workflows.StepRunning || old.EffectID != ab.Step.EffectID {
			continue
		}
		if err := cancel(ctx); err != nil {
			return false, err
		}
		s.steps[ab.RunID][j] = end
		return true, nil
	}
	return false, nil
}

// BusiestWorkflows implements workflows.RunStore.
func (s *Store) BusiestWorkflows(_ context.Context, since time.Time, n int) ([]workflows.RunUse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type key struct{ workflow, channel uuid.UUID }
	use := map[key]*workflows.RunUse{}
	for _, r := range s.runs {
		recent := r.CreatedAt.After(since) && r.State != workflows.RunSkipped
		open := r.State == workflows.RunRunning || r.State == workflows.RunWaiting
		if !recent && !open || r.PersonID != (uuid.UUID{}) {
			continue
		}
		k := key{r.WorkflowID, r.ChannelID}
		if use[k] == nil {
			use[k] = &workflows.RunUse{WorkflowID: r.WorkflowID, Name: s.nameOf(r.WorkflowID), ChannelID: r.ChannelID}
		}
		if recent {
			use[k].LastHour++
		}
		if open {
			use[k].Open++
		}
	}
	out := make([]workflows.RunUse, 0, len(use))
	for _, u := range use {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b workflows.RunUse) int {
		return cmp.Or(b.LastHour-a.LastHour, b.Open-a.Open, a.WorkflowID.Compare(b.WorkflowID), a.ChannelID.Compare(b.ChannelID))
	})
	return out[:min(n, len(out))], nil
}

// nameOf is a stored workflow's name, empty for one the store lacks.
func (s *Store) nameOf(id uuid.UUID) string {
	for _, w := range s.workflows {
		if w.ID == id {
			return w.Name
		}
	}
	return ""
}

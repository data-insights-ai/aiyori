// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// schedule is a workflow's next time and the version it is of.
type schedule struct {
	version int
	due     time.Time
}

// VersionOf implements workflows.RunStore.
func (s *Store) VersionOf(_ context.Context, workflowID uuid.UUID, version int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.versions[workflowID] {
		if v.Number == version {
			return bytes.Clone(v.Definition), nil
		}
	}
	return nil, workflows.ErrNotFound
}

// Triggered implements workflows.RunStore.
func (s *Store) Triggered(_ context.Context, kind string, channelID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		var def struct {
			Trigger struct {
				Kind  string `json:"kind"`
				Place string `json:"place"`
			} `json:"trigger"`
		}
		if !w.Enabled || w.OwnerID == (uuid.UUID{}) || json.Unmarshal(w.Definition, &def) != nil {
			continue
		}
		if def.Trigger.Kind == kind && cmp.Or(def.Trigger.Place, w.ChannelID.String()) == channelID.String() {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// InsertRun implements workflows.RunStore.
func (s *Store) InsertRun(_ context.Context, r workflows.Run, l workflows.RunLimits) (workflows.Run, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.insertRun(r, l)
}

func (s *Store) insertRun(r workflows.Run, l workflows.RunLimits) (workflows.Run, bool, error) {
	hour, open := 0, 0
	for _, o := range s.runs {
		if o.WorkflowID != r.WorkflowID {
			continue
		}
		if o.TriggerKey == r.TriggerKey {
			return cloneRun(o), false, nil
		}
		if o.CreatedAt.After(r.CreatedAt.Add(-time.Hour)) && o.State != workflows.RunSkipped {
			hour++
		}
		if o.State == workflows.RunRunning || o.State == workflows.RunWaiting {
			open++
		}
	}
	r = workflows.Limited(r, hour, open, l)
	s.runs = append(s.runs, cloneRun(r))
	s.after(r)
	return cloneRun(r), true, nil
}

func (s *Store) after(r workflows.Run) {
	if r.State == workflows.RunRunning {
		s.enqueued = append(s.enqueued, r.ID)
	}
	s.runEvents = append(s.runEvents, workflows.RunEventOf(r))
}

// Run implements workflows.RunStore.
func (s *Store) Run(_ context.Context, id uuid.UUID) (workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.runIndex(id)
	if i < 0 {
		return workflows.Run{}, workflows.ErrNotFound
	}
	return cloneRun(s.runs[i]), nil
}

// Runs implements workflows.RunStore.
func (s *Store) Runs(_ context.Context, workflowID, before uuid.UUID, limit int) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range slices.Backward(s.sorted()) {
		if r.WorkflowID == workflowID && (before == (uuid.UUID{}) || r.ID.Compare(before) < 0) && len(out) < limit {
			out = append(out, cloneRun(r))
		}
	}
	return out, nil
}

// RunsStartedBy implements workflows.RunStore.
func (s *Store) RunsStartedBy(_ context.Context, userID uuid.UUID) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range s.sorted() {
		if r.StartedBy == userID {
			out = append(out, cloneRun(r))
		}
	}
	return out, nil
}

func (s *Store) sorted() []workflows.Run {
	out := slices.Clone(s.runs)
	slices.SortFunc(out, func(a, b workflows.Run) int { return a.ID.Compare(b.ID) })
	return out
}

// RunSteps implements workflows.RunStore.
func (s *Store) RunSteps(_ context.Context, runID uuid.UUID) ([]workflows.StepRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.steps[runID]), nil
}

// ClaimStep implements workflows.RunStore.
func (s *Store) ClaimStep(_ context.Context, runID uuid.UUID, step workflows.StepRun) (workflows.StepRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.runIndex(runID)
	if i < 0 {
		return workflows.StepRun{}, workflows.ErrNotFound
	}
	if r := s.runs[i]; r.State != workflows.RunRunning || r.Position != step.Path {
		return workflows.StepRun{}, fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
	}
	if j := s.stepIndex(runID, step.Path); j >= 0 {
		if had := s.steps[runID][j]; had.State == workflows.StepRunning {
			return had, nil
		}
		s.steps[runID][j] = step
		return step, nil
	}
	if s.steps == nil {
		s.steps = map[uuid.UUID][]workflows.StepRun{}
	}
	s.steps[runID] = append(s.steps[runID], step)
	return step, nil
}

// MoveRun implements workflows.RunStore.
func (s *Store) MoveRun(_ context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.runIndex(next.ID)
	if i < 0 {
		return workflows.ErrNotFound
	}
	was := s.runs[i]
	if was.State != from.State || was.Position != from.Position {
		return fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
	}
	s.runs[i] = cloneRun(next)
	for _, st := range steps {
		s.putStep(next.ID, st)
	}
	if next.State == workflows.RunRunning {
		s.enqueued = append(s.enqueued, next.ID)
	}
	s.runEvents = append(s.runEvents, ev)
	if next.State.Ended() && !was.State.Ended() {
		s.startQueued(next.WorkflowID, next.UpdatedAt)
	}
	return nil
}

// putStep stores a step's record, in place of the one at its path.
func (s *Store) putStep(runID uuid.UUID, st workflows.StepRun) {
	if j := s.stepIndex(runID, st.Path); j >= 0 {
		s.steps[runID][j] = st
		return
	}
	if s.steps == nil {
		s.steps = map[uuid.UUID][]workflows.StepRun{}
	}
	s.steps[runID] = append(s.steps[runID], st)
}

// startQueued makes the workflow's oldest queued run running.
func (s *Store) startQueued(workflowID uuid.UUID, at time.Time) {
	oldest := -1
	for j, r := range s.runs {
		if r.WorkflowID == workflowID && r.State == workflows.RunQueued && (oldest < 0 || r.CreatedAt.Before(s.runs[oldest].CreatedAt)) {
			oldest = j
		}
	}
	if oldest >= 0 {
		s.runs[oldest].State, s.runs[oldest].UpdatedAt = workflows.RunRunning, at
		s.after(s.runs[oldest])
	}
}

// WakeRuns implements workflows.RunStore.
func (s *Store) WakeRuns(_ context.Context, now time.Time, limit int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for i, r := range s.runs {
		if n < limit && r.State == workflows.RunWaiting && (!r.WaitUntil.After(now) || !r.Deadline.After(now)) {
			s.runs[i].State, s.runs[i].WaitUntil, s.runs[i].UpdatedAt = workflows.RunRunning, time.Time{}, now
			s.enqueued = append(s.enqueued, r.ID)
			n++
		}
	}
	return n, nil
}

// FailedInARow implements workflows.RunStore.
func (s *Store) FailedInARow(_ context.Context, workflowID uuid.UUID, n int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ended []workflows.Run
	for _, r := range s.runs {
		if r.WorkflowID == workflowID && r.State.Ended() && r.State != workflows.RunSkipped {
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
func (s *Store) DueSchedule(_ context.Context, now time.Time, l workflows.RunLimits, fire workflows.Fire) (bool, workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.workflows {
		if !scheduled(w) {
			continue
		}
		sc, known := s.schedules[w.ID]
		if known && sc.version == w.Version && sc.due.After(now) {
			continue
		}
		current := known && sc.version == w.Version && !sc.due.Before(w.UpdatedAt)
		next, start, err := fire(clone(w), sc.due, current)
		if err != nil {
			return true, workflows.Run{}, err
		}
		if s.schedules == nil {
			s.schedules = map[uuid.UUID]schedule{}
		}
		s.schedules[w.ID] = schedule{version: w.Version, due: next}
		if start == nil {
			return true, workflows.Run{}, nil
		}
		r, added, err := s.insertRun(*start, l)
		if !added {
			r = workflows.Run{}
		}
		return true, r, err
	}
	return false, workflows.Run{}, nil
}

// scheduled reports whether w is an enabled workflow with an owner whose
// trigger is a schedule.
func scheduled(w workflows.Workflow) bool {
	var def struct {
		Trigger struct {
			Kind string `json:"kind"`
		} `json:"trigger"`
	}
	return w.Enabled && w.OwnerID != (uuid.UUID{}) && json.Unmarshal(w.Definition, &def) == nil && def.Trigger.Kind == "schedule"
}

// SetAccount implements workflows.RunStore.
func (s *Store) SetAccount(_ context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(workflowID)
	if i < 0 {
		return uuid.UUID{}, workflows.ErrNotFound
	}
	if s.workflows[i].AccountID == (uuid.UUID{}) {
		s.workflows[i].AccountID = accountID
	}
	return s.workflows[i].AccountID, nil
}

// Enqueued are the runs whose job the store would have enqueued, in
// order, and forgets them: a test works them as River would.
func (s *Store) Enqueued() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.enqueued
	s.enqueued = nil
	return out
}

// RunEvents are the runs' events the store would have written, in order.
func (s *Store) RunEvents() []workflows.RunEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.runEvents)
}

func (s *Store) runIndex(id uuid.UUID) int {
	return slices.IndexFunc(s.runs, func(r workflows.Run) bool { return r.ID == id })
}

func (s *Store) stepIndex(runID uuid.UUID, path string) int {
	return slices.IndexFunc(s.steps[runID], func(st workflows.StepRun) bool { return st.Path == path })
}

func cloneRun(r workflows.Run) workflows.Run {
	r.Data = maps.Clone(r.Data)
	return r
}

// Queue records the runs whose job a postgres store enqueues, for the
// store's integration test.
type Queue struct {
	mu  sync.Mutex
	ids []uuid.UUID
}

// EnqueueTx records runID.
func (q *Queue) EnqueueTx(_ context.Context, _ pgx.Tx, runID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ids = append(q.ids, runID)
	return nil
}

// Enqueued returns the runs enqueued since it was last asked.
func (q *Queue) Enqueued() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.ids
	q.ids = nil
	return out
}

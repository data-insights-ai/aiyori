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
	"time"
	"uuid"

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
		var def trigger
		if !w.Enabled || w.OwnerID == (uuid.UUID{}) || json.Unmarshal(w.Definition, &def) != nil {
			continue
		}
		if def.Trigger.Kind == kind && cmp.Or(def.Trigger.Place, w.ChannelID.String()) == channelID.String() {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// trigger is the kind and place of a definition's trigger.
type trigger struct {
	Trigger struct {
		Kind  string `json:"kind"`
		Place string `json:"place"`
	} `json:"trigger"`
}

// TriggeredEverywhere implements workflows.RunStore.
func (s *Store) TriggeredEverywhere(_ context.Context, kind string, after uuid.UUID, limit int) ([]workflows.Armed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Armed
	for _, w := range s.workflows {
		var def trigger
		if w.Acts() && w.ID.Compare(after) > 0 && json.Unmarshal(w.Definition, &def) == nil && def.Trigger.Kind == kind {
			since, ok := s.enabledAt[w.ID]
			if !ok {
				since = w.CreatedAt
			}
			// A new version starts counting anew, as in the Postgres store.
			if vs := s.versions[w.ID]; len(vs) > 0 && vs[len(vs)-1].CreatedAt.After(since) {
				since = vs[len(vs)-1].CreatedAt
			}
			out = append(out, workflows.Armed{Workflow: clone(w), Since: since})
		}
	}
	slices.SortFunc(out, func(a, b workflows.Armed) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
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
		if o.ChannelID != r.ChannelID {
			continue // the limits count per channel
		}
		if o.CreatedAt.After(r.CreatedAt.Add(-time.Hour)) && o.State != workflows.RunSkipped {
			hour++
		}
		if o.State == workflows.RunRunning || o.State == workflows.RunWaiting {
			open++
		}
	}
	r = workflows.Limited(r, hour, open, l)
	stored := cloneRun(r)
	stored.Held = false // as the database keeps it
	s.runs = append(s.runs, stored)
	s.after(r)
	return cloneRun(r), true, nil
}

func (s *Store) after(r workflows.Run) {
	if r.State == workflows.RunRunning && !r.Held {
		s.enqueued = append(s.enqueued, r.ID)
	}
	s.runEvents = append(s.runEvents, workflows.RunEventOf(r))
}

// RunByTrigger implements workflows.RunStore.
func (s *Store) RunByTrigger(_ context.Context, workflowID uuid.UUID, triggerKey string) (workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		if r.WorkflowID == workflowID && r.TriggerKey == triggerKey {
			return cloneRun(r), nil
		}
	}
	return workflows.Run{}, workflows.ErrNotFound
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
func (s *Store) Runs(_ context.Context, workflowID, channelID, before uuid.UUID, limit int) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range slices.Backward(s.sorted()) {
		if r.WorkflowID == workflowID && (channelID == (uuid.UUID{}) || r.ChannelID == channelID) &&
			(before == (uuid.UUID{}) || r.ID.Compare(before) < 0) && len(out) < limit {
			out = append(out, cloneRun(r))
		}
	}
	return out, nil
}

// RunsOf implements workflows.RunStore.
func (s *Store) RunsOf(_ context.Context, userID uuid.UUID) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range s.sorted() {
		if names(r, userID) || r.PersonID == userID {
			out = append(out, cloneRun(r))
		}
	}
	return out, nil
}

// names reports whether r names the person: started it, or its trigger
// names them.
func names(r workflows.Run, userID uuid.UUID) bool {
	id := userID.String()
	return r.StartedBy == userID || r.Data["trigger.person"] == id || r.Data["trigger.author"] == id || r.Data["trigger.member"] == id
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
	if r := s.runs[i]; r.State != workflows.RunRunning || !r.At(step.Path) {
		return workflows.StepRun{}, fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
	}
	if j := s.stepIndex(runID, step.Path); j >= 0 {
		had := s.steps[runID][j]
		if had.State == workflows.StepRunning {
			return had, nil
		}
		if had.Acted() {
			step.EffectID = had.EffectID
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
	i, err := s.unmoved(from)
	if err != nil {
		return err
	}
	was := s.runs[i]
	s.runs[i] = cloneRun(next)
	s.runs[i].Held = false // as the database keeps it
	for _, st := range steps {
		s.putStep(next.ID, st)
	}
	if next.State == workflows.RunRunning && !next.Held {
		s.enqueued = append(s.enqueued, next.ID)
	}
	if s.Audit != nil {
		for _, e := range ev.Acted {
			s.Audit.Record(context.Background(), e)
		}
	}
	s.keepUnconfirmed(ev.Unconfirmed)
	s.runEvents = append(s.runEvents, ev)
	if next.State.Ended() && holdsPlace(was.State) {
		s.startQueued(next.WorkflowID, next.ChannelID, next.UpdatedAt)
	}
	return nil
}

// unmoved is the index of the run from read, if it is still as from left
// it.
func (s *Store) unmoved(from workflows.Run) (int, error) {
	i := s.runIndex(from.ID)
	if i < 0 {
		return -1, workflows.ErrNotFound
	}
	if was := s.runs[i]; was.State != from.State || was.Position != from.Position || !was.UpdatedAt.Equal(from.UpdatedAt) {
		return -1, fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
	}
	return i, nil
}

// holdsPlace reports whether a run in st counts among the runs at once.
func holdsPlace(st workflows.RunState) bool {
	return st == workflows.RunRunning || st == workflows.RunWaiting
}

// RetryRun implements workflows.RunStore.
func (s *Store) RetryRun(_ context.Context, next, from workflows.Run, l workflows.RunLimits) (workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.unmoved(from)
	if err != nil {
		return workflows.Run{}, err
	}
	if len(s.runs[i].Data) == 0 {
		return workflows.Run{}, workflows.ErrDataExpired
	}
	w := s.index(from.WorkflowID)
	if w < 0 {
		return workflows.Run{}, workflows.ErrNotFound
	}
	if at := s.workflows[w]; !at.Acts() || at.Version != from.Version {
		return workflows.Run{}, fmt.Errorf("%w: the workflow is disabled or at another version", workflows.ErrConflict)
	}
	next.State = workflows.RunRunning
	if s.open(from.WorkflowID, from.ChannelID) >= l.AtOnce {
		next.State = workflows.RunQueued
	}
	s.runs[i] = cloneRun(next)
	s.after(next)
	return cloneRun(next), nil
}

// open counts the workflow's runs in a channel that hold a place among
// the runs at once.
func (s *Store) open(workflowID, channelID uuid.UUID) int {
	n := 0
	for _, r := range s.runs {
		if r.WorkflowID == workflowID && r.ChannelID == channelID && holdsPlace(r.State) {
			n++
		}
	}
	return n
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

// startQueued makes the workflow's oldest queued run of a channel running.
func (s *Store) startQueued(workflowID, channelID uuid.UUID, at time.Time) {
	oldest := -1
	for j, r := range s.runs {
		if r.WorkflowID == workflowID && r.ChannelID == channelID && r.State == workflows.RunQueued && r.Deadline.After(at) &&
			(oldest < 0 || r.CreatedAt.Before(s.runs[oldest].CreatedAt)) {
			oldest = j
		}
	}
	if oldest >= 0 {
		s.runs[oldest].State, s.runs[oldest].UpdatedAt = workflows.RunRunning, at
		s.after(s.runs[oldest])
	}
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

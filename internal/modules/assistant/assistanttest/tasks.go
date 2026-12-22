// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

type taskData struct {
	tasks  map[uuid.UUID]tasks.AssistantTask
	events []tasks.Event
}

func (d taskData) clone() taskData {
	return taskData{tasks: maps.Clone(d.tasks), events: slices.Clone(d.events)}
}

// Tasks is an in-memory tasks.Store (moduletest.Memory): events count
// only when their transaction commits.
type Tasks struct {
	m   *moduletest.Memory[taskData]
	now func() time.Time
}

// NewTasks returns an empty store whose clock, the database's in the real
// one, is now.
func NewTasks(now func() time.Time) *Tasks {
	return &Tasks{now: now, m: moduletest.NewMemory(taskData{tasks: map[uuid.UUID]tasks.AssistantTask{}}, taskData.clone)}
}

func (s *Tasks) lock() func() { return s.m.Lock() }

func (s *Tasks) data() *taskData { return s.m.Data() }

// Events returns the committed events.
func (s *Tasks) Events() []tasks.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// InTx implements tasks.Store.
func (s *Tasks) InTx(ctx context.Context, fn func(context.Context, tasks.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[taskData]) error { return fn(ctx, &Tasks{m: m, now: s.now}) })
}

// Emit implements tasks.Store.
func (s *Tasks) Emit(_ context.Context, e tasks.Event) error {
	s.data().events = append(s.data().events, e)
	return nil
}

// EraseTasksOf implements tasks.Store.
func (s *Tasks) EraseTasksOf(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().tasks, func(_ uuid.UUID, t tasks.AssistantTask) bool { return t.UserID == userID })
	return nil
}

// InsertAssistantTask implements tasks.Store.
func (s *Tasks) InsertAssistantTask(_ context.Context, t tasks.AssistantTask) error {
	defer s.lock()()
	s.data().tasks[t.ID] = t
	return nil
}

// AssistantTask implements tasks.Store.
func (s *Tasks) AssistantTask(_ context.Context, id uuid.UUID) (tasks.AssistantTask, error) {
	defer s.lock()()
	t, ok := s.data().tasks[id]
	if !ok {
		return tasks.AssistantTask{}, tasks.ErrNotFound
	}
	return t, nil
}

// AssistantTaskForUpdate implements tasks.Store.
func (s *Tasks) AssistantTaskForUpdate(ctx context.Context, id uuid.UUID) (tasks.AssistantTask, error) {
	return s.AssistantTask(ctx, id)
}

// UpdateAssistantTask implements tasks.Store.
func (s *Tasks) UpdateAssistantTask(_ context.Context, t tasks.AssistantTask) error {
	defer s.lock()()
	old, ok := s.data().tasks[t.ID]
	if !ok {
		return tasks.ErrNotFound
	}
	old.RunAt, old.AttemptID, old.ClaimedUntil, old.Status, old.Canceled = t.RunAt, t.AttemptID, t.ClaimedUntil, t.Status, t.Canceled
	s.data().tasks[t.ID] = old
	return nil
}

// SetAssistantTaskStatus implements tasks.Store.
func (s *Tasks) SetAssistantTaskStatus(_ context.Context, id uuid.UUID, status string) error {
	defer s.lock()()
	t, ok := s.data().tasks[id]
	if !ok {
		return tasks.ErrNotFound
	}
	t.Status = status
	s.data().tasks[id] = t
	return nil
}

// DeleteAssistantTask implements tasks.Store.
func (s *Tasks) DeleteAssistantTask(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().tasks, id)
	return nil
}

// AssistantTasksOf implements tasks.Store.
func (s *Tasks) AssistantTasksOf(_ context.Context, userID, assistantID, after uuid.UUID, limit int) ([]tasks.AssistantTask, error) {
	defer s.lock()()
	var out []tasks.AssistantTask
	for _, t := range s.data().tasks {
		mine := assistantID == (uuid.UUID{}) && t.UserID == userID || assistantID != (uuid.UUID{}) && t.AssistantID == assistantID
		if mine && !t.Copied && t.ID.Compare(after) > 0 {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b tasks.AssistantTask) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// CountAssistantTasksOf implements tasks.Store.
func (s *Tasks) CountAssistantTasksOf(_ context.Context, userID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().tasks, func(t tasks.AssistantTask) bool { return t.UserID == userID }), nil
}

// CountAssistantTasksBy implements tasks.Store.
func (s *Tasks) CountAssistantTasksBy(_ context.Context, assistantID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().tasks, func(t tasks.AssistantTask) bool { return t.AssistantID == assistantID }), nil
}

// ClaimAssistantTask implements tasks.Store.
func (s *Tasks) ClaimAssistantTask(_ context.Context, lease time.Duration, newID uuid.UUID) (tasks.AssistantTask, error) {
	defer s.lock()()
	now := s.now()
	var due []tasks.AssistantTask
	for _, t := range s.data().tasks {
		if !t.RunAt.IsZero() && !t.RunAt.After(now) && !t.ClaimedUntil.After(now) {
			due = append(due, t)
		}
	}
	if len(due) == 0 {
		return tasks.AssistantTask{}, tasks.ErrNotFound
	}
	t := slices.MinFunc(due, func(a, b tasks.AssistantTask) int { return a.RunAt.Compare(b.RunAt) })
	if t.AttemptID == (uuid.UUID{}) {
		t.AttemptID = newID
	}
	t.ClaimedUntil = now.Add(lease)
	s.data().tasks[t.ID] = t
	return t, nil
}

// LongJobsBefore implements tasks.Store.
func (s *Tasks) LongJobsBefore(_ context.Context, before time.Time, after tasks.LongJobCursor, limit int) ([]tasks.AssistantTask, error) {
	defer s.lock()()
	byKey := func(at time.Time, id uuid.UUID, b tasks.AssistantTask) int {
		if c := at.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return id.Compare(b.ID)
	}
	var out []tasks.AssistantTask
	for _, t := range s.data().tasks {
		if t.Kind == tasks.KindConnector && t.CreatedAt.Before(before) && byKey(after.CreatedAt, after.ID, t) < 0 {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b tasks.AssistantTask) int { return byKey(a.CreatedAt, a.ID, b) })
	return out[:min(limit, len(out))], nil
}

// MarkCopied marks the task id copied into a workflow, as the upgrade to
// 0.5.0 does.
func (s *Tasks) MarkCopied(id uuid.UUID) {
	defer s.lock()()
	if t, ok := s.data().tasks[id]; ok {
		t.Copied = true
		s.data().tasks[id] = t
	}
}

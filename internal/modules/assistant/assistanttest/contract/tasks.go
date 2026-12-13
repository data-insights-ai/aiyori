// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// tasksCases are what a tasks.Store holds of the follow-ups, recurring
// tasks and connectors' long jobs.
var tasksCases = cases{
	{"a task is stored, changed in a transaction and deleted", storedTasks},
	{"a person's and an assistant's tasks are listed by id and counted", listedTasks},
	{"the earliest due task is claimed for a lease, its attempt kept", claimedTasks},
	{"the connectors' long jobs are listed oldest first after a cursor", longJobs},
}

// task is a follow-up of ada's for bot due at minute.
func task(ada, bot uuid.UUID, minute int) tasks.AssistantTask {
	return tasks.AssistantTask{ID: uuid.NewV7(), Kind: tasks.KindFollowUp, AssistantID: bot, UserID: ada, ChannelID: uuid.NewV7(), Asked: chat.AskedByMention,
		Instruction: "Ask again.", RunAt: at(minute), CreatedAt: at(minute)}
}

// insertTask stores t.
func insertTask(t *testing.T, s Stores, in tasks.AssistantTask) tasks.AssistantTask {
	t.Helper()
	if err := s.Tasks.InsertAssistantTask(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	return in
}

func taskIDs(list []tasks.AssistantTask) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, k := range list {
		out[i] = k.ID
	}
	return out
}

func storedTasks(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	in := task(ada, bot, 1)
	in.KeyID, in.ThreadRootID, in.Depth, in.AgentDepth, in.Guests = uuid.NewV7(), uuid.NewV7(), 1, 2, true
	in.SetByRun = uuid.NewV7()
	insertTask(t, s, in)
	recurring := task(ada, bot, 2)
	recurring.Kind, recurring.Asked, recurring.PersonSet = tasks.KindRecurring, chat.AskedByDirect, true
	recurring.Repeat, recurring.TimeZone = tasks.RepeatWeekdays, "Europe/Vienna"
	insertTask(t, s, recurring)
	got := must(s.Tasks.AssistantTask(ctx, in.ID))(t)
	if got.Kind != tasks.KindFollowUp || got.AssistantID != bot || got.UserID != ada || got.ChannelID != in.ChannelID || got.ThreadRootID != in.ThreadRootID ||
		got.KeyID != in.KeyID || got.Asked != chat.AskedByMention || got.Instruction != "Ask again." || got.Depth != 1 || got.AgentDepth != 2 || !got.Guests ||
		!got.RunAt.Equal(at(1)) || !got.CreatedAt.Equal(at(1)) || got.AttemptID != (uuid.UUID{}) || got.SetByRun != in.SetByRun || got.PersonSet {
		t.Errorf("stored: %+v", got)
	}
	if got := must(s.Tasks.AssistantTask(ctx, recurring.ID))(t); got.Repeat != tasks.RepeatWeekdays || got.TimeZone != "Europe/Vienna" || !got.PersonSet {
		t.Errorf("a recurring task the person set: %+v", got)
	}
	err := s.Tasks.InTx(ctx, func(ctx context.Context, tx tasks.Store) error {
		locked := must(tx.AssistantTaskForUpdate(ctx, in.ID))(t)
		locked.RunAt, locked.Status, locked.Canceled, locked.Instruction = at(9), "waiting", true, "ignored"
		if err := tx.UpdateAssistantTask(ctx, locked); err != nil {
			return err
		}
		return tx.Emit(ctx, tasks.Event{UserID: ada, TaskID: in.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := must(s.Tasks.AssistantTask(ctx, in.ID))(t); !got.RunAt.Equal(at(9)) || got.Status != "waiting" || !got.Canceled || got.Instruction != "Ask again." {
		t.Errorf("changed, its instruction kept: %+v", got)
	}
	rolledBack := errors.New("rolled back")
	if err := s.Tasks.InTx(ctx, func(ctx context.Context, tx tasks.Store) error {
		if err := tx.SetAssistantTaskStatus(ctx, in.ID, "lost"); err != nil {
			return err
		}
		return rolledBack
	}); !errors.Is(err, rolledBack) {
		t.Fatalf("the transaction: %v", err)
	}
	if got := must(s.Tasks.AssistantTask(ctx, in.ID))(t); got.Status != "waiting" {
		t.Errorf("a failed transaction changes nothing: %q", got.Status)
	}
	if err := s.Tasks.DeleteAssistantTask(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	gone := in
	for name, err := range map[string]error{
		"read":    second(s.Tasks.AssistantTask(ctx, in.ID)),
		"changed": s.Tasks.UpdateAssistantTask(ctx, gone),
		"status":  s.Tasks.SetAssistantTaskStatus(ctx, in.ID, "x"),
	} {
		if !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("a deleted task %s: %v", name, err)
		}
	}
}

func listedTasks(t *testing.T, s Stores) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first, second := insertTask(t, s, task(ada, bot, 1)), insertTask(t, s, task(ada, uuid.NewV7(), 2))
	bobs := insertTask(t, s, task(bob, bot, 3))
	if got := taskIDs(must(s.Tasks.AssistantTasksOf(ctx, ada, uuid.UUID{}, uuid.UUID{}, 10))(t)); !equalIDs(got, first.ID, second.ID) {
		t.Errorf("ada's, by id: %v", got)
	}
	if got := taskIDs(must(s.Tasks.AssistantTasksOf(ctx, ada, uuid.UUID{}, first.ID, 10))(t)); !equalIDs(got, second.ID) {
		t.Errorf("after the first: %v", got)
	}
	if got := taskIDs(must(s.Tasks.AssistantTasksOf(ctx, ada, bot, uuid.UUID{}, 10))(t)); !equalIDs(got, first.ID, bobs.ID) {
		t.Errorf("the assistant's: %v", got)
	}
	if got := taskIDs(must(s.Tasks.AssistantTasksOf(ctx, ada, uuid.UUID{}, uuid.UUID{}, 1))(t)); !equalIDs(got, first.ID) {
		t.Errorf("at most one: %v", got)
	}
	if n := must(s.Tasks.CountAssistantTasksOf(ctx, ada))(t); n != 2 {
		t.Errorf("ada's counted: %d", n)
	}
	if n := must(s.Tasks.CountAssistantTasksBy(ctx, bot))(t); n != 2 {
		t.Errorf("the assistant's counted: %d", n)
	}
	if err := s.Tasks.EraseTasksOf(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if n := must(s.Tasks.CountAssistantTasksBy(ctx, bot))(t); n != 1 {
		t.Errorf("after ada's are erased: %d", n)
	}
}

func claimedTasks(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	later, first := insertTask(t, s, task(ada, bot, 2)), insertTask(t, s, task(ada, bot, 1))
	future := task(ada, bot, 1)
	future.RunAt = time.Now().Add(24 * time.Hour).Truncate(time.Microsecond).UTC()
	insertTask(t, s, future)
	attempt := uuid.NewV7()
	claim := func(lease time.Duration, newID uuid.UUID) (tasks.AssistantTask, error) {
		return s.Tasks.ClaimAssistantTask(ctx, lease, newID)
	}
	if got := must(claim(0, attempt))(t); got.ID != first.ID || got.AttemptID != attempt {
		t.Errorf("the earliest due, a first attempt: %+v", got)
	}
	if got := must(claim(time.Hour, uuid.NewV7()))(t); got.ID != first.ID || got.AttemptID != attempt || !got.ClaimedUntil.After(time.Now()) {
		t.Errorf("its lease ended, claimed again with its attempt: %+v", got)
	}
	if got := must(claim(time.Hour, uuid.NewV7()))(t); got.ID != later.ID {
		t.Errorf("the next due: %+v", got)
	}
	if _, err := claim(time.Hour, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("none due: %v", err)
	}
}

func longJobs(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	job := func(minute int) tasks.AssistantTask {
		k := task(ada, bot, minute)
		k.Kind, k.RunAt, k.ReplyID, k.ServerID = tasks.KindConnector, time.Time{}, uuid.NewV7(), uuid.NewV7()
		k.Tool, k.RemoteID, k.Status = "export", "job-1", "queued"
		return insertTask(t, s, k)
	}
	late, early, middle := job(5), job(1), job(3)
	if err := s.Tasks.SetAssistantTaskStatus(ctx, early.ID, "half done"); err != nil {
		t.Fatal(err)
	}
	job(20)
	insertTask(t, s, task(ada, bot, 2))
	got := must(s.Tasks.LongJobsBefore(ctx, at(10), tasks.LongJobCursor{}, 10))(t)
	if !equalIDs(taskIDs(got), early.ID, middle.ID, late.ID) {
		t.Errorf("before minute 10, oldest first: %v", taskIDs(got))
	}
	if got[0].Tool != "export" || got[0].RemoteID != "job-1" || got[0].Status != "half done" ||
		got[0].ServerID != early.ServerID || got[0].ReplyID != early.ReplyID || !got[0].RunAt.IsZero() {
		t.Errorf("a long job: %+v", got[0])
	}
	after := tasks.LongJobCursor{CreatedAt: middle.CreatedAt, ID: middle.ID}
	if got := taskIDs(must(s.Tasks.LongJobsBefore(ctx, at(10), after, 10))(t)); !equalIDs(got, late.ID) {
		t.Errorf("after the middle one: %v", got)
	}
	if got := taskIDs(must(s.Tasks.LongJobsBefore(ctx, at(10), tasks.LongJobCursor{}, 1))(t)); !equalIDs(got, early.ID) {
		t.Errorf("at most one: %v", got)
	}
}

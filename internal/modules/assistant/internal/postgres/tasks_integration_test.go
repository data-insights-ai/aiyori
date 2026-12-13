// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// keepTasks keeps, as the work login, two due follow-ups of bot, Ada's
// first, then Bob's, a follow-up of another assistant for Ada due in an
// hour, and that assistant's long job for her.
func keepTasks(t *testing.T, work *postgres.Tasks, ada, bot uuid.UUID) (first, second, job tasks.AssistantTask) {
	t.Helper()
	other := uuid.NewV7()
	past := time.Now().Add(-time.Hour)
	keep := func(task tasks.AssistantTask) tasks.AssistantTask {
		t.Helper()
		task.ID, task.ChannelID, task.Asked, task.CreatedAt = uuid.NewV7(), uuid.NewV7(), chat.AskedByMention, past
		if task.Kind == "" {
			task.Kind, task.Instruction, task.Depth = tasks.KindFollowUp, "Look again.", 1
		}
		if err := work.InsertAssistantTask(t.Context(), task); err != nil {
			t.Fatalf("insert as work: %v", err)
		}
		return task
	}
	first = keep(tasks.AssistantTask{AssistantID: bot, UserID: ada, RunAt: past})
	second = keep(tasks.AssistantTask{AssistantID: bot, UserID: uuid.NewV7(), RunAt: past.Add(time.Minute)})
	keep(tasks.AssistantTask{AssistantID: other, UserID: ada, RunAt: time.Now().Add(time.Hour)})
	job = keep(tasks.AssistantTask{
		Kind: tasks.KindConnector, AssistantID: other, UserID: ada, ReplyID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "drive__export", RemoteID: "t1",
	})
	return first, second, job
}

// The tasks as the logins use them: the work role keeps them, the api
// claims a due one by the database's clock (a retry after the lease
// keeps its attempt id), lists them per person and per assistant,
// deletes one while it is claimed and erases a person's.
func TestTasksAgainstPostgreSQL(t *testing.T) {
	app, name := testdb.New(t)
	ctx := t.Context()
	events := outbox.NewWriter(outbox.Table(app), nil)
	work := postgres.NewTasks(testdb.Pool(t, name, "aiyori_work"), events)
	store := postgres.NewTasks(app, events)
	ada, bot := uuid.NewV7(), uuid.NewV7()
	first, second, job := keepTasks(t, work, ada, bot)

	attempt := uuid.NewV7()
	claimed, err := store.ClaimAssistantTask(ctx, -time.Second, attempt) // a lease that ended at once
	if err != nil || claimed.ID != first.ID || claimed.AttemptID != attempt {
		t.Fatalf("claim %+v: %v", claimed, err)
	}
	retry, err := store.ClaimAssistantTask(ctx, time.Minute, uuid.NewV7())
	if err != nil || retry.ID != first.ID || retry.AttemptID != attempt {
		t.Fatalf("retry %+v: %v, want attempt %v", retry, err, attempt)
	}
	if next, err := store.ClaimAssistantTask(ctx, time.Minute, uuid.NewV7()); err != nil || next.ID != second.ID {
		t.Fatalf("next claim %+v: %v", next, err)
	}
	if _, err := store.ClaimAssistantTask(ctx, time.Minute, uuid.NewV7()); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("nothing else due: %v", err)
	}
	if mine, err := store.AssistantTasksOf(ctx, ada, uuid.UUID{}, uuid.UUID{}, 10); err != nil || len(mine) != 3 {
		t.Fatalf("Ada's %+v: %v", mine, err)
	}
	if ofBot, err := store.AssistantTasksOf(ctx, ada, bot, uuid.UUID{}, 10); err != nil || len(ofBot) != 2 || ofBot[0].ID != first.ID || ofBot[1].ID != second.ID {
		t.Fatalf("the assistant's %+v: %v", ofBot, err)
	}
	if jobs, err := store.LongJobsBefore(ctx, time.Now(), tasks.LongJobCursor{}, 10); err != nil || len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("long jobs %+v: %v", jobs, err)
	}
	if err := store.InTx(ctx, func(ctx context.Context, tx tasks.Store) error {
		if err := tx.DeleteAssistantTask(ctx, first.ID); err != nil {
			return err
		}
		return tx.Emit(ctx, tasks.Event{UserID: ada, TaskID: first.ID})
	}); err != nil {
		t.Fatalf("delete while claimed: %v", err)
	}
	if _, err := store.AssistantTask(ctx, first.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("after the delete: %v", err)
	}
	if err := store.EraseTasksOf(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if left, _ := store.AssistantTasksOf(ctx, ada, uuid.UUID{}, uuid.UUID{}, 10); len(left) != 0 {
		t.Errorf("after the erasure: %+v", left)
	}
}

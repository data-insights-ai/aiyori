// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// keptLongJobs is the tasks' fake store as the sweep reads it.
type keptLongJobs struct{ *assistanttest.Tasks }

func (keptLongJobs) LongJob(context.Context, uuid.UUID) (tasks.AssistantTask, error) {
	return tasks.AssistantTask{}, tasks.ErrNotFound
}
func (keptLongJobs) LongJobProgress(context.Context, uuid.UUID, string) error { return nil }
func (keptLongJobs) EndLongJob(context.Context, uuid.UUID) error              { return nil }

// The sweep reads every page of the long jobs, live ones among them, so
// an orphan kept behind hundreds of running jobs is reached too; jobs
// newer than its time are left for later.
func TestTheSweepReadsEveryPageOfLongJobs(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	store := assistanttest.NewTasks(func() time.Time { return now })
	const kept = 450
	for i := range kept + 3 {
		created := now.Add(-time.Hour + time.Duration(i/2)*time.Second) // pairs share a time: the id breaks the tie
		if i >= kept {
			created = now.Add(time.Minute)
		}
		job := tasks.AssistantTask{
			ID: uuid.NewV7(), Kind: tasks.KindConnector, AssistantID: uuid.NewV7(), UserID: uuid.NewV7(), ChannelID: uuid.NewV7(),
			Asked: chat.AskedByMention, ReplyID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "drive__export", RemoteID: "t", CreatedAt: created,
		}
		if err := store.InsertAssistantTask(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	f := tasks.NewLongJobs(tasks.LongJobPorts{Store: keptLongJobs{store}, Now: func() time.Time { return now }})
	got, err := f.LongJobsBefore(t.Context(), now)
	if err != nil || len(got) != kept {
		t.Fatalf("listed %d of %d: %v", len(got), kept, err)
	}
}

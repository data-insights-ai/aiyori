// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// oneLongJob is a store that holds one long job.
type oneLongJob struct {
	keptLongJobs
	job tasks.AssistantTask
}

func (s oneLongJob) LongJob(context.Context, uuid.UUID) (tasks.AssistantTask, error) {
	return s.job, nil
}

// openAnswer is the chat a job's answer is open in.
type openAnswer struct{}

func (openAnswer) Message(context.Context, uuid.UUID) (chat.MessageView, error) {
	return chat.MessageView{Answer: chat.Answer{State: chat.AnswerWaiting}}, nil
}

func (openAnswer) WriteAnswer(context.Context, uuid.UUID, string, chat.Answer) error { return nil }

// polling records the scope each status is asked with.
type polling struct {
	runs.Connectors
	scopes []runs.RunScope
}

func (p *polling) TaskStatus(_ context.Context, s runs.RunScope, _ uuid.UUID, _ string) (connectors.Task, error) {
	p.scopes = append(p.scopes, s)
	return connectors.Task{}, errors.New("not now")
}

// A long job started beside a guest (docs/explanation/guests.md) is followed with the run's
// guest flag, so its polling never signs in with the organization's
// connection (connectors.Runtime, guests_test.go there).
func TestALongJobBesideAGuestIsFollowedAsItsRun(t *testing.T) {
	for _, guests := range []bool{true, false} {
		job := tasks.AssistantTask{
			ID: uuid.NewV7(), Kind: tasks.KindConnector, AssistantID: uuid.NewV7(), UserID: uuid.NewV7(), ChannelID: uuid.NewV7(),
			Asked: chat.AskedByMention, ReplyID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "drive__export", RemoteID: "t", Guests: guests,
		}
		now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
		job.CreatedAt = now
		conns := &polling{}
		f := tasks.NewLongJobs(tasks.LongJobPorts{Store: oneLongJob{job: job}, Connectors: conns, Chat: openAnswer{}, Now: func() time.Time { return now }})
		if _, err := f.Follow(t.Context(), job.ID); err != nil {
			t.Fatal(err)
		}
		if len(conns.scopes) != 1 || conns.scopes[0].Guests != guests || conns.scopes[0].ChannelID != job.ChannelID {
			t.Errorf("guests %v: polled with %+v", guests, conns.scopes)
		}
	}
}

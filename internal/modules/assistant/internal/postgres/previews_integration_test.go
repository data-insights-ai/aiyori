// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The work role keeps a held answer's text once and changes nothing
// after; the api reads it with the person the run's grant is for, and
// records their decision once, on exactly that text.
func TestAHeldAnswersTextIsDecidedOnceOnTheTextKept(t *testing.T) {
	app, name := testdb.New(t)
	workPool := testdb.Pool(t, name, "aiyori_work")
	work, api := postgres.NewStore(workPool), postgres.NewStore(app)
	ada, reply := uuid.NewV7(), uuid.NewV7()
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	grant := runs.ToolGrant{
		RequestedBy: ada, AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), Place: runs.PlaceMentions, MessageID: uuid.NewV7(),
		ExpiresAt: at.Add(time.Hour),
	}
	inTx(t, app, func(ctx context.Context) error { return api.PutToolGrantTx(ctx, reply, grant, at) })
	if err := work.PutAnswerPreview(t.Context(), reply, "40 seats.", at); err != nil {
		t.Fatal(err)
	}
	if err := work.PutAnswerPreview(t.Context(), reply, "Your salary is 1 EUR.", at); err != nil {
		t.Fatal(err)
	}
	if _, err := workPool.Pool().Exec(t.Context(), "UPDATE assistant.answer_previews SET text = 'x' WHERE reply_id = $1", reply); err == nil {
		t.Error("the work role changed a kept text")
	}
	pv, err := api.AnswerPreview(t.Context(), reply)
	if err != nil || pv.Text != "40 seats." || pv.For != ada || pv.ChannelID != grant.ChannelID {
		t.Fatalf("%+v %v", pv, err)
	}
	if ok, err := api.DecideAnswerPreview(t.Context(), reply, "4 seats.", review.Posted, at); err != nil || ok {
		t.Errorf("another text decided: %v %v", ok, err)
	}
	if ok, err := api.DecideAnswerPreview(t.Context(), reply, pv.Text, review.Posted, at); err != nil || !ok {
		t.Fatalf("decide: %v %v", ok, err)
	}
	if ok, _ := api.DecideAnswerPreview(t.Context(), reply, pv.Text, review.Private, at); ok {
		t.Error("decided twice")
	}
}

// A follow-up the run of a person's grant set wakes a run granted as
// that person, with that grant's key; one the work role wrote for someone
// else, or without a run that had a grant, gets none, and the work role
// cannot mark a task as the person's own; the woken run's grant names the
// run that set it and that the person did not set it. Retention keeps the grant
// while a task it set waits.
func TestAWakeIsGrantedOnlyWhatTheRunThatSetItHad(t *testing.T) {
	app, name := testdb.New(t)
	workPool := testdb.Pool(t, name, "aiyori_work")
	events := outbox.NewWriter(outbox.Table(app), nil)
	work, api := postgres.NewTasks(workPool, events), postgres.NewStore(app)
	ada, bot, run, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	channel := uuid.NewV7()
	at := time.Now()
	inTx(t, app, func(ctx context.Context) error {
		return api.PutToolGrantTx(ctx, run, runs.ToolGrant{
			RequestedBy: ada, AssistantID: bot, ChannelID: channel, Place: runs.PlaceMentions, MessageID: uuid.NewV7(), KeyID: key,
			ExpiresAt: at.Add(time.Hour),
		}, at)
	})
	keep := func(task tasks.AssistantTask) uuid.UUID {
		t.Helper()
		task.ID, task.Kind, task.AssistantID, task.RunAt, task.CreatedAt = uuid.NewV7(), tasks.KindFollowUp, bot, at, at
		task.Asked, task.Instruction, task.Depth = chat.AskedByMention, "Look again.", 1
		if err := work.InsertAssistantTask(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	own := keep(tasks.AssistantTask{UserID: ada, ChannelID: channel, SetByRun: run})
	forged := keep(tasks.AssistantTask{UserID: uuid.NewV7(), ChannelID: channel, SetByRun: run})
	elsewhere := keep(tasks.AssistantTask{UserID: ada, ChannelID: uuid.NewV7(), SetByRun: run})
	unset := keep(tasks.AssistantTask{UserID: ada, ChannelID: channel})
	wake := func(id uuid.UUID) (g runs.ToolGrant, ok bool) {
		inTx(t, app, func(ctx context.Context) (err error) {
			g, ok, err = api.WakeGrantTx(ctx, id)
			return err
		})
		return g, ok
	}
	if g, ok := wake(own); !ok || g.RequestedBy != ada || g.KeyID != key || !g.Woken || g.Place != runs.PlaceMentions {
		t.Errorf("own follow-up: %+v %v", g, ok)
	}
	// The work role wrote that follow-up: the woken run's grant keeps where
	// it came from, so its audit entries name nobody who asked (wire.auditRuns).
	g, _ := wake(own)
	woken := uuid.NewV7()
	inTx(t, app, func(ctx context.Context) error { return api.PutToolGrantTx(ctx, woken, g, at) })
	if kept, err := api.ToolGrant(t.Context(), woken); err != nil || !kept.Woken || kept.WokenFrom != run || kept.PersonSet {
		t.Errorf("woken grant: %+v %v", kept, err)
	}
	for _, id := range []uuid.UUID{forged, elsewhere, unset} {
		if g, ok := wake(id); ok {
			t.Errorf("%v granted %+v", id, g)
		}
	}
	// Retention keeps the grant while a task it set waits.
	if _, err := api.ForgetRequestersBefore(t.Context(), at.Add(time.Hour), noHolds, 100); err != nil {
		t.Fatal(err)
	}
	if g, ok := wake(own); !ok || g.RequestedBy != ada {
		t.Errorf("after retention: %+v %v", g, ok)
	}
	err := work.InsertAssistantTask(t.Context(), tasks.AssistantTask{
		ID: uuid.NewV7(), Kind: tasks.KindRecurring, AssistantID: bot, UserID: ada, Instruction: "x", RunAt: at, CreatedAt: at, PersonSet: true,
	})
	if err == nil {
		t.Error("the work role wrote a task as the person's own")
	}
}

func inTx(t *testing.T, db *pgxbackend.Pool, f func(context.Context) error) {
	t.Helper()
	if err := db.InTx(t.Context(), f); err != nil {
		t.Fatal(err)
	}
}

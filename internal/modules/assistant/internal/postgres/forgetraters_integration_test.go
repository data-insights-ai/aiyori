// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A rating changed while retention waits on its row keeps its rater:
// retention checks its age again once the change committed.
func TestRetentionKeepsTheRaterOfARatingChangedMeanwhile(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := context.Background()
	settings, f := postgres.NewStore(pool), postgres.NewFeedback(pool)
	at := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	id, rater := uuid.NewV7(), uuid.NewV7()
	saveTwoVersions(t, settings, f, id, at)
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: id, ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: rater, Trigger: runs.TriggerMention,
		Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: at,
	}
	if _, err := settings.StartRun(ctx, run, 30); err != nil {
		t.Fatal(err)
	}
	r := feedback.Rating{ID: uuid.NewV7(), AnswerID: run.ID, AssistantID: id, RaterID: rater, Helpful: true, RatedAt: at}
	if err := f.SaveRating(ctx, r, nil); err != nil {
		t.Fatal(err)
	}

	// The change holds the row and commits only once retention waits on it.
	change, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(ctx) //nolint:errcheck // committed below
	_, err = change.Exec(ctx, `UPDATE assistant.ratings SET rated_at = $3 WHERE run_id = $1 AND rater_id = $2`, run.ID, rater, at.AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	forgot := make(chan int, 1)
	go func() {
		n, err := f.ForgetRatersBefore(ctx, at.Add(time.Hour), 10)
		if err != nil {
			t.Error(err)
		}
		forgot <- n
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := change.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := <-forgot; n != 0 {
		t.Errorf("retention forgot %d raters of ratings changed meanwhile", n)
	}
	if mine, err := f.RatingsOf(ctx, rater, []uuid.UUID{run.ID}); err != nil || len(mine) != 1 {
		t.Errorf("the changed rating: %+v, %v", mine, err)
	}
}

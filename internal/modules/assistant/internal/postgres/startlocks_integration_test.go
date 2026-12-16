// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// startingBehind starts step while another start holds key and has
// inserted its run (insert, with its trigger and the ids it names), not
// yet committed: step's start waits for it, then counts it.
func startingBehind(t *testing.T, pool *pgxbackend.Pool, key, insert string, args []any, step runs.Run, perHour int) bool {
	t.Helper()
	store := postgres.NewStore(pool)
	ctx := context.Background()
	held, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := held.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", key); err != nil {
		t.Fatal(err)
	}
	if _, err := held.Exec(ctx, insert, args...); err != nil {
		t.Fatal(err)
	}
	var started bool
	var startErr error
	var done sync.WaitGroup
	done.Go(func() { started, startErr = store.StartRun(ctx, step, perHour) })
	testdb.AwaitLockWait(t, pool, 1)
	if err := held.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if startErr != nil {
		t.Fatal(startErr)
	}
	return started
}

// workflowStep is a workflow's assistant step of owner, paid by channel.
func workflowStep(owner, channel uuid.UUID, at time.Time) runs.Run {
	return runs.Run{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), RequestedBy: owner, Trigger: runs.TriggerWorkflow,
		Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: at, WorkflowRunID: uuid.NewV7(), BilledChannelID: channel,
	}
}

const insertRun = `INSERT INTO assistant.runs (id, assistant_id, channel_id, message_id, requested_by, trigger, payer, state, started_at, event_rule_id)
VALUES ($1, $2, $3, $4, $5, $6, 'channel', 'writing', $7, $8)`

// A step starts under its owner's lock too: a mention of the owner that
// holds it with the last run of their hour makes the step wait, which then
// counts it and does not start.
func TestAStepWaitsForItsOwnersStartAndCountsIt(t *testing.T) {
	pool, _ := testdb.New(t)
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	owner := uuid.NewV7()
	step := workflowStep(owner, uuid.NewV7(), at)
	step.PersonPerHour = 1
	args := []any{uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), owner, string(runs.TriggerMention), at, nil}
	if startingBehind(t, pool, owner.String(), insertRun, args, step, 10) {
		t.Error("the step started past its owner's hour, which the mention filled meanwhile")
	}
}

// A step starts under the paying channel's lock of its event rules: a
// rule that holds it with the last run of the channel's hour makes the
// step wait, which then counts it and does not start.
func TestAStepWaitsForItsChannelsRuleAndCountsIt(t *testing.T) {
	pool, _ := testdb.New(t)
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	channel := uuid.NewV7()
	step := workflowStep(uuid.NewV7(), channel, at)
	args := []any{uuid.NewV7(), uuid.NewV7(), channel, uuid.NewV7(), uuid.NewV7(), string(runs.TriggerEventRule), at, uuid.NewV7()}
	if startingBehind(t, pool, "channel:"+channel.String()+":eventRule", insertRun, args, step, 1) {
		t.Error("the step started past its channel's hour, which an event rule filled meanwhile")
	}
}

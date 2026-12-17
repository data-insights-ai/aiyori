// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// resumedJobs records the jobs the store resumes.
type resumedJobs struct{ jobs []chat.AnswerJob }

func (q *resumedJobs) EnqueueSandboxTx(context.Context, pgx.Tx, uuid.UUID) error { return nil }

func (q *resumedJobs) ResumeTx(_ context.Context, _ pgx.Tx, j chat.AnswerJob, _ uuid.UUID) error {
	q.jobs = append(q.jobs, j)
	return nil
}

// A woken run deep in a chain of agents stays itself through what the
// store keeps for it: the job its confirmation resumes and the job of the
// script run it queued carry its wake and its depth, though the run has
// no message that asked.
func TestAWokenRunKeepsItsWakeAndDepthThroughTheStore(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &resumedJobs{}
	work := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	woken := func() chat.AnswerJob {
		return chat.AnswerJob{
			ReplyID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), Asked: chat.AskedByDirect,
			Wake:       &wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Ask again.", Depth: 1, AgentDepth: chat.MaxAgentDepth},
			AgentDepth: chat.MaxAgentDepth,
		}
	}
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, Job: woken(), Call: runs.ToolCall{ID: "1", Name: "travel__send_message"},
		Target: "connectors/travel", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	if err := work.Ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if decided, err := api.Decide(t.Context(), c, runs.ConfirmationConfirmed, false, at); err != nil || !decided {
		t.Fatalf("decide: %v, %v", decided, err)
	}
	if len(queue.jobs) != 1 || queue.jobs[0].AgentDepth != chat.MaxAgentDepth || queue.jobs[0].Wake == nil || queue.jobs[0].Wake.Instruction != "Ask again." {
		t.Fatalf("resumed %+v", queue.jobs)
	}
	store := postgres.NewSandboxes(pool, queue)
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"offline": 1}, Capacity: runs.Resources{CPUMillis: 500, MemoryMiB: 1024}, PerPerson: 1, PerChannel: 1, PerTemplate: 1,
	}
	sc := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox, Job: woken(), Call: runs.ToolCall{ID: "2", Name: "run_skill_script"},
		Target: "skills/convert", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	run := sandbox.SandboxRun{
		ID: uuid.NewV7(), ConfirmationID: sc.ID, Job: sc.Job, CallID: "2", SkillID: uuid.NewV7(), Digest: "sha256:" + hex64, Script: "scripts/convert.py",
		Network: "offline", Resources: runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second},
	}
	if _, err := store.Queue(t.Context(), sc, run, l, at); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Run(t.Context(), run.ID); err != nil || got.Job.AgentDepth != chat.MaxAgentDepth || got.Job.Wake == nil {
		t.Fatalf("run %+v: %v", got.Job, err)
	}
}

// A wake is the person's material like the turns: a confirmation another
// one supersedes, and one that erasure ends, keeps none.
func TestErasureLeavesNoWake(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &resumedJobs{}
	work := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	j := chat.AnswerJob{
		ReplyID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), Asked: chat.AskedByDirect,
		Wake: &wakes.Wake{Kind: wakes.WakeTask, ItemID: uuid.NewV7(), Instruction: "Read my mail."},
	}
	ask := func() uuid.UUID {
		c := runs.Confirmation{
			ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, Job: j, Call: runs.ToolCall{ID: "1", Name: "mail__read"},
			Target: "connectors/mail", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
		}
		if err := work.Ask(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	wakeless := func(id uuid.UUID) bool {
		var none bool
		if err := app.Pool().QueryRow(t.Context(), "SELECT wake IS NULL FROM assistant.confirmations WHERE id = $1", id).Scan(&none); err != nil {
			t.Fatal(err)
		}
		return none
	}
	first := ask()
	second := ask() // supersedes the first
	if !wakeless(first) || wakeless(second) {
		t.Fatalf("superseded keeps a wake: %v, the pending one has none: %v", !wakeless(first), wakeless(second))
	}
	if err := api.ErasePerson(t.Context(), j.RequestedBy, at); err != nil {
		t.Fatal(err)
	}
	if !wakeless(second) {
		t.Error("erasure left the wake")
	}
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest/contract"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The stores hold the contracts the fakes hold, each part as the login
// that uses it: every query, constraint and grant they need. Their
// changes go into the outbox, as in the api.
func TestTheStoresHoldTheStoreContracts(t *testing.T) {
	contract.Run(t, func(t *testing.T) contract.Stores {
		pool, name := testdb.New(t)
		workPool := testdb.Pool(t, name, "aiyori_work")
		events, workEvents := outbox.NewWriter(outbox.Table(pool), nil), outbox.NewWriter(outbox.Table(workPool), nil)
		tell, workTell := postgres.WithOutbox(events), postgres.WithOutbox(workEvents)
		plain := postgres.NewStore(pool)
		return contract.Stores{
			Assistants: postgres.NewStore(pool, tell), Grants: plain,
			Runs:      runStore{Store: plain, work: postgres.NewStore(workPool)},
			Previews:  previews{Store: plain, work: postgres.NewStore(workPool)},
			Skills:    postgres.NewSkills(pool, tell),
			Proposals: skillProposals{SkillProposals: postgres.NewSkillProposals(pool, tell), work: postgres.NewSkillProposals(workPool, workTell)},
			Billing:   postgres.NewBilling(pool, tell),
			Hooks:     postgres.NewHooks(pool, events, nil), TrustUses: postgres.NewHooks(pool, events, nil),
			Confirmations: confirmations{Hooks: postgres.NewHooks(pool, events, resumeQueue{}), work: postgres.NewHooks(workPool, workEvents, nil)},
			Feedback:      feedbackStore{Feedback: postgres.NewFeedback(pool, tell), work: postgres.NewFeedback(workPool, workTell)},
			EventRules:    postgres.NewEventRules(pool, tell), Tasks: taskStore{Tasks: postgres.NewTasks(pool, events), work: postgres.NewTasks(workPool, workEvents)},
			Summaries:  summaryStore{Summaries: postgres.NewSummaries(pool, noneHeld), work: postgres.NewSummaries(workPool, nil)},
			Workspaces: postgres.NewWorkspaces(pool, noScope),
			Sandboxes: sandboxRuns{Sandboxes: postgres.NewSandboxes(workPool, resumeQueue{}), ScriptInputs: postgres.NewScriptInputs(pool),
				RunOutputs: postgres.NewRunOutputs(pool), commands: postgres.NewWorkspaces(pool, noScope)},
		}
	})
}

// previews are read and decided in the api, and put by the work role.
type previews struct {
	*postgres.Store
	work *postgres.Store
}

func (p previews) PutAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, at time.Time) error {
	return p.work.PutAnswerPreview(ctx, replyID, text, at)
}

// skillProposals are made and counted by the work role, and read and
// decided in the api.
type skillProposals struct {
	*postgres.SkillProposals
	work *postgres.SkillProposals
}

func (p skillProposals) InsertProposal(ctx context.Context, in proposals.Proposal, files []skills.File, told []notify.Message, ev assistant.Event) error {
	return p.work.InsertProposal(ctx, in, files, told, ev)
}

func (p skillProposals) Pending(ctx context.Context, id uuid.UUID, scope skills.Scope, owner uuid.UUID) (int, error) {
	return p.work.Pending(ctx, id, scope, owner)
}

// confirmations are asked, expired, taken and pruned by the work role,
// and listed and decided in the api.
type confirmations struct {
	*postgres.Hooks
	work *postgres.Hooks
}

func (c confirmations) Ask(ctx context.Context, in runs.Confirmation) error {
	return c.work.Ask(ctx, in)
}

func (c confirmations) Latest(ctx context.Context, replyID uuid.UUID) (runs.Confirmation, error) {
	return c.work.Latest(ctx, replyID)
}

func (c confirmations) Take(ctx context.Context, id uuid.UUID, by runs.Resumer, at time.Time) (bool, error) {
	return c.work.Take(ctx, id, by, at)
}

func (c confirmations) Expire(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	return c.work.Expire(ctx, id, at)
}

func (c confirmations) Expired(ctx context.Context, t time.Time, limit int) ([]runs.Confirmation, error) {
	return c.work.Expired(ctx, t, limit)
}

func (c confirmations) Prune(ctx context.Context, before, decidedBefore time.Time) error {
	return c.work.Prune(ctx, before, decidedBefore)
}

// resumeQueue takes a decision's job in its transaction, as the queue
// does.
type resumeQueue struct{}

func (resumeQueue) ResumeTx(_ context.Context, tx pgx.Tx, _ chat.AnswerJob, _ uuid.UUID) error {
	if tx == nil {
		return errors.New("no transaction")
	}
	return nil
}

// feedbackStore keeps the feedback in the api; the work role answers and
// finishes the evaluations.
type feedbackStore struct {
	*postgres.Feedback
	work *postgres.Feedback
}

func (f feedbackStore) SaveAnswer(ctx context.Context, evaluationID uuid.UUID, a feedback.Answer, runID uuid.UUID, ev assistant.Event) error {
	return f.work.SaveAnswer(ctx, evaluationID, a, runID, ev)
}

func (f feedbackStore) FinishEvaluation(ctx context.Context, id uuid.UUID, state feedback.State, at time.Time, ev assistant.Event) error {
	return f.work.FinishEvaluation(ctx, id, state, at, ev)
}

// summaryStore writes and reads the summaries in the work role, and lists,
// deletes and expires them in the api.
type summaryStore struct {
	*postgres.Summaries
	work *postgres.Summaries
}

func (s summaryStore) Summary(ctx context.Context, key summaries.SummaryKey) (summaries.Summary, bool, error) {
	return s.work.Summary(ctx, key)
}

func (s summaryStore) SaveSummary(ctx context.Context, in summaries.Summary, after uuid.UUID) (bool, error) {
	return s.work.SaveSummary(ctx, in, after)
}

func (s summaryStore) DropSummary(ctx context.Context, key summaries.SummaryKey) error {
	return s.work.DropSummary(ctx, key)
}

// noneHeld is chat's answer that no legal hold keeps any of the messages.
func noneHeld(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// noScope is chat's answer that no legal hold holds anything: both
// lists empty, never nil.
func noScope(context.Context) (records.HeldScope, error) {
	return records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}, nil
}

// sandboxRuns are queued, admitted and finished by the work role; the
// api's internal routes read a running one.
type sandboxRuns struct {
	*postgres.Sandboxes
	*postgres.ScriptInputs
	*postgres.RunOutputs
	commands *postgres.Workspaces
}

func (s sandboxRuns) CommandRunOf(ctx context.Context, id uuid.UUID) (workfiles.CommandRun, error) {
	return s.commands.CommandRunOf(ctx, id)
}

func (resumeQueue) EnqueueSandboxTx(_ context.Context, tx pgx.Tx, _ uuid.UUID) error {
	if tx == nil {
		return errors.New("no transaction")
	}
	return nil
}

// runStore starts, retries and finishes runs in the work role, and reads
// and forgets them in the api.
type runStore struct {
	*postgres.Store
	work *postgres.Store
}

func (r runStore) StartRun(ctx context.Context, in runs.Run, perHour int) (bool, error) {
	return r.work.StartRun(ctx, in, perHour)
}

func (r runStore) FinishRun(ctx context.Context, in runs.Run) error {
	return r.work.FinishRun(ctx, in)
}

func (r runStore) EndRun(ctx context.Context, in runs.Run) error {
	return r.work.EndRun(ctx, in)
}

// The progress of runs is the work role's alone.
func (r runStore) KeepProgress(ctx context.Context, p progress.Kept) error {
	return r.work.KeepProgress(ctx, p)
}

func (r runStore) Progress(ctx context.Context, id uuid.UUID) (progress.Kept, error) {
	return r.work.Progress(ctx, id)
}

func (r runStore) TakeDecided(ctx context.Context, p progress.Kept, by runs.Resumer) (bool, error) {
	return r.work.TakeDecided(ctx, p, by)
}

func (r runStore) SettleProgress(ctx context.Context, in runs.Run, at time.Time) (bool, error) {
	return r.work.SettleProgress(ctx, in, at)
}

func (r runStore) DropProgress(ctx context.Context, id, confirmation uuid.UUID) error {
	return r.work.DropProgress(ctx, id, confirmation)
}

func (r runStore) LeftProgress(ctx context.Context, before time.Time) ([]chat.AnswerJob, error) {
	return r.work.LeftProgress(ctx, before)
}

func (r runStore) PruneProgress(ctx context.Context, before time.Time) error {
	return r.work.PruneProgress(ctx, before)
}

// taskStore lets the work role set follow-ups and tasks and the progress
// of a long job; the api sets a person's own tasks and the rest.
type taskStore struct {
	*postgres.Tasks
	work *postgres.Tasks
}

func (s taskStore) InsertAssistantTask(ctx context.Context, t tasks.AssistantTask) error {
	if t.PersonSet {
		return s.Tasks.InsertAssistantTask(ctx, t)
	}
	return s.work.InsertAssistantTask(ctx, t)
}

func (s taskStore) SetAssistantTaskStatus(ctx context.Context, id uuid.UUID, status string) error {
	return s.work.SetAssistantTaskStatus(ctx, id, status)
}

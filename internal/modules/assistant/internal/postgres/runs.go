// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// StartRun implements assistant.Runs: under the advisory lock of the
// person, or of the channel for an observe run, it counts the runs of the
// last hour and inserts the new one, in one transaction, so two replicas
// cannot both start the last allowed run.
func (s *Store) StartRun(ctx context.Context, r runs.Run, perHour int) (bool, error) {
	started := false
	err := s.db.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		// A workflow's step takes its owner's lock after its channel's; no
		// other run takes two, so none waits the other way round.
		if err := q.LockRuns(ctx, rateKey(r)); err != nil {
			return err
		}
		if r.PersonPerHour > 0 {
			if err := q.LockRuns(ctx, r.RequestedBy.String()); err != nil {
				return err
			}
		}
		again, err := q.RunExists(ctx, r.ID)
		if err != nil {
			return err
		}
		if !again {
			ok, err := withinHour(ctx, q, r, perHour)
			if err != nil || !ok {
				return err
			}
		}
		started = true
		err = q.StartRun(ctx, gen.StartRunParams{
			ID: r.ID, AssistantID: r.AssistantID, ChannelID: nullable(r.ChannelID), MessageID: nullable(r.MessageID), RequestedBy: r.RequestedBy,
			Trigger: string(r.Trigger), Payer: string(r.Payer), StartedAt: r.StartedAt, EventRuleID: nullable(r.EventRuleID),
			WorkflowRunID: nullable(r.WorkflowRunID), BilledChannelID: nullable(r.BilledChannelID),
		})
		if err != nil || r.ToolGrant == nil {
			return err
		}
		return q.PutToolGrant(ctx, grantParams(r.ID, *r.ToolGrant, r.StartedAt))
	})
	return started && err == nil, err
}

// FinishRun implements assistant.Runs.
func (s *Store) FinishRun(ctx context.Context, r runs.Run) error {
	return s.changes.inTx(ctx, s.usageChanged(ctx, r), func(q *gen.Queries) error {
		// An end without usage took none over: another records it.
		if r.Usage.Model != "" {
			if err := q.SettleProgress(ctx, r.ID); err != nil {
				return err
			}
		}
		return q.FinishRun(ctx, finishOf(r))
	})
}

// EndRun implements assistant.Runs.
func (s *Store) EndRun(ctx context.Context, r runs.Run) error {
	event, f := s.usageChanged(ctx, r), finishOf(r)
	return s.changes.inTxOf(ctx, func(q *gen.Queries) ([]assistant.Event, error) {
		n, err := q.EndRun(ctx, gen.EndRunParams{ID: f.ID, State: f.State, Problem: f.Problem, FinishedAt: f.FinishedAt})
		if err != nil || n == 0 {
			return nil, err
		}
		return []assistant.Event{event}, nil
	})
}

func finishOf(r runs.Run) gen.FinishRunParams {
	var problem *string
	if r.Problem != "" {
		problem = new(string(r.Problem))
	}
	u := r.Usage
	return gen.FinishRunParams{
		ID: r.ID, State: string(r.State), Problem: problem, Model: u.Model,
		InputTokens: count(u.InputTokens), OutputTokens: count(u.OutputTokens),
		CacheReadTokens: count(u.CacheReadTokens), CacheWriteTokens: count(u.CacheWriteTokens),
		CostUsd: u.CostUSD, FinishedAt: r.FinishedAt, Provider: r.Provider, KeyScope: keyScope(r), KeyID: nullable(r.KeyID), Payer: string(r.Payer),
		CompactionFailed: r.CompactionFailed,
		AssistantVersion: version(r.AssistantVersion), Skills: orEmpty(u.Skills), Tools: orEmpty(u.Tools),
	}
}

// usageChanged is ai_usage.changed of a run for the admins and the person
// who asked, who read the usage; nobody without WithAdmins, and only the
// person who asked when the admins cannot be listed (logged).
func (s *Store) usageChanged(ctx context.Context, r runs.Run) assistant.Event {
	ev := assistant.Event{Type: assistant.UsageChanged, ID: r.ID}
	if s.changes.admins == nil {
		return ev
	}
	admins, err := s.changes.admins.AdminIDs(ctx)
	if err != nil {
		s.changes.log.WarnContext(ctx, "assistant: list the admins for a run's usage", slog.String("run", r.ID.String()), slog.Any("err", err))
	}
	for _, id := range append(admins, r.RequestedBy) {
		if id != (uuid.UUID{}) && id != r.AssistantID {
			ev.Topics = append(ev.Topics, chat.UserTopic(id))
		}
	}
	slices.Sort(ev.Topics)
	ev.Topics = slices.Compact(ev.Topics)
	return ev
}

// WorkflowRunCosts implements module.RunCosts.
func (s *Store) WorkflowRunCosts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	rows, err := s.q(ctx).WorkflowRunCosts(ctx, ids)
	out := make(map[uuid.UUID]float64, len(rows))
	for _, r := range rows {
		out[r.WorkflowRunID] = r.CostUsd
	}
	return out, err
}

// Run returns a recorded run; assistant.ErrNotFound when there is none.
func (s *Store) Run(ctx context.Context, id uuid.UUID) (runs.Run, error) {
	row, err := s.q(ctx).Run(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs.Run{}, assistant.ErrNotFound
	}
	if err != nil {
		return runs.Run{}, err
	}
	out := runs.Run{
		ID: row.ID, AssistantID: row.AssistantID, ChannelID: maybe.Value(row.ChannelID), RequestedBy: row.RequestedBy,
		Trigger: runs.Trigger(row.Trigger), Payer: runs.Payer(row.Payer), State: chat.AnswerState(row.State),
		Usage: runs.Usage{
			Model: row.Model, InputTokens: int(row.InputTokens), OutputTokens: int(row.OutputTokens),
			CacheReadTokens: int(row.CacheReadTokens), CacheWriteTokens: int(row.CacheWriteTokens), CostUSD: row.CostUsd,
			Tools: row.Tools, Skills: row.Skills,
		},
		StartedAt: row.StartedAt, FinishedAt: row.FinishedAt, CompactionFailed: row.CompactionFailed,
		AssistantVersion: int(row.AssistantVersion.Int32), EventRuleID: maybe.Value(row.EventRuleID), WorkflowRunID: maybe.Value(row.WorkflowRunID),
		BilledChannelID: maybe.Value(row.BilledChannelID),
	}
	if row.Problem != nil {
		out.Problem = chat.AnswerProblem(*row.Problem)
	}
	if row.MessageID != nil {
		out.MessageID = *row.MessageID
	}
	if row.KeyID != nil {
		out.KeyID = *row.KeyID
	}
	if row.KeyScope != nil {
		out.KeyScope = runs.KeyScope(*row.KeyScope)
	}
	out.Provider = row.Provider
	return out, nil
}

// count stores a token count; providers report far less than the column holds.
func count(n int) int32 { return safecast.IntToInt32(max(n, 0)) }

// keyScope is the scope of the key that paid r; NULL when none did.
func keyScope(r runs.Run) *string {
	if r.KeyScope == "" {
		return nil
	}
	return new(string(r.KeyScope))
}

// nullable stores a zero id as NULL: the configured fallback key, no key,
// a slash command's missing message and an evaluation's missing channel.
func nullable(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}

// observing says r is a run counted per channel: one of observe mode, an
// event rule's or a workflow's step's that a channel pays.
func observing(r runs.Run) bool {
	return r.Trigger == runs.TriggerObserve || r.Trigger == runs.TriggerObserveReply || channelHour(r)
}

// channelHour says r counts in its channel's hour of event rules: an
// event rule's run, or a workflow's step a channel pays. A person's own
// workflow's step, paid by the personal side, counts in its person's.
func channelHour(r runs.Run) bool {
	return r.Trigger == runs.TriggerEventRule || r.Trigger == runs.TriggerWorkflow && r.Payer != runs.PayerPersonal
}

// hourOf are the triggers whose runs share r's channel's hour: a
// workflow's assistant steps count against the event rules' (docs/explanation/workflows.md,
// "Billing"), and the event rules against theirs.
func hourOf(t runs.Trigger) []runs.Trigger {
	if t == runs.TriggerEventRule || t == runs.TriggerWorkflow {
		return []runs.Trigger{runs.TriggerEventRule, runs.TriggerWorkflow}
	}
	return []runs.Trigger{t}
}

// rateKey is what the hourly rate of r is counted by: its channel and
// trigger for an observe run, else the person who asked.
func rateKey(r runs.Run) string {
	if observing(r) {
		return "channel:" + hourChannel(r).String() + ":" + string(hourOf(r.Trigger)[0])
	}
	if searching(r) {
		return "search:" + r.RequestedBy.String()
	}
	return r.RequestedBy.String()
}

// searching reports whether r is a person's own workspace search through
// the API, which counts against the searches of the hour.
func searching(r runs.Run) bool {
	return r.Trigger == runs.TriggerSearch && r.AssistantID == (uuid.UUID{})
}

// hourChannel is the channel whose hour counts r: the one that pays a
// workflow's step, else its own.
func hourChannel(r runs.Run) uuid.UUID {
	return cmp.Or(r.BilledChannelID, r.ChannelID)
}

// withinHour reports whether r may start within perHour runs of its
// hour (runsInHour) and, for a workflow's step, within its owner's own
// (PersonPerHour), which counts every run they requested.
func withinHour(ctx context.Context, q *gen.Queries, r runs.Run, perHour int) (bool, error) {
	n, err := runsInHour(ctx, q, r)
	if err != nil || n >= int64(perHour) {
		return false, err
	}
	if r.PersonPerHour == 0 {
		return true, nil
	}
	mine, err := q.RunsSince(ctx, gen.RunsSinceParams{RequestedBy: r.RequestedBy, StartedAt: r.StartedAt.Add(-time.Hour)})
	return err == nil && mine < int64(r.PersonPerHour), err
}

// runsInHour counts the runs of the last hour before r that r's rate
// counts: the channel's runs of its observe trigger, a person's searches
// through the API, or the person's runs.
func runsInHour(ctx context.Context, q *gen.Queries, r runs.Run) (int64, error) {
	since := r.StartedAt.Add(-time.Hour)
	if channelHour(r) {
		// The channel's rules and the steps of the workflows it pays for
		// share its hour (docs/explanation/workflows.md, "Billing").
		channel := hourChannel(r)
		row, err := q.ObserveRunsSince(ctx, gen.ObserveRunsSinceParams{ChannelID: &channel, Trigger: string(runs.TriggerEventRule), Since: since})
		if err != nil {
			return 0, err
		}
		steps, err := q.BilledRunsSince(ctx, gen.BilledRunsSinceParams{ChannelID: &channel, Since: since})
		return row.Runs + steps, err
	}
	if observing(r) {
		row, err := q.ObserveRunsSince(ctx, gen.ObserveRunsSinceParams{ChannelID: &r.ChannelID, Trigger: string(r.Trigger), Since: since})
		return row.Runs, err
	}
	if searching(r) {
		return q.SearchesSince(ctx, gen.SearchesSinceParams{RequestedBy: r.RequestedBy, StartedAt: since})
	}
	return q.RunsSince(ctx, gen.RunsSinceParams{RequestedBy: r.RequestedBy, StartedAt: since})
}

// ObserveWindow implements assistant.Runs.
func (s *Store) ObserveWindow(ctx context.Context, channelID uuid.UUID, trigger runs.Trigger, since time.Time) (int, time.Time, error) {
	row, err := s.q(ctx).ObserveRunsSince(ctx, gen.ObserveRunsSinceParams{ChannelID: &channelID, Trigger: string(trigger), Since: since})
	return int(row.Runs), row.Oldest, err
}

// CommandRun implements assistant.CommandRuns.
func (s *Store) CommandRun(ctx context.Context, id uuid.UUID) (runs.Run, error) {
	return s.Run(ctx, id)
}

// OpenEvaluationRuns implements feedback.OpenRuns.
func (s *Store) OpenEvaluationRuns(ctx context.Context, before time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).OpenEvaluationRuns(ctx, before)
}

// OpenCommandRuns implements assistant.CommandRuns.
func (s *Store) OpenCommandRuns(ctx context.Context, before time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).OpenCommandRuns(ctx, before)
}

// version is a settings' version as a nullable column: NULL for 0.
func version(v int) pgtype.Int4 {
	if v <= 0 || v > math.MaxInt32 {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(v), Valid: true}
}

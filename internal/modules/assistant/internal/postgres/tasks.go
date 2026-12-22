// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Tasks implements tasks.Store on assistant.tasks. Events go into the
// outbox in the same transaction, so a rolled-back change sends nothing.
type Tasks struct {
	db     *pgxbackend.Pool
	events *outbox.Writer
}

// NewTasks returns the store on db, writing events through events.
func NewTasks(db *pgxbackend.Pool, events *outbox.Writer) *Tasks {
	return &Tasks{db: db, events: events}
}

// InTx implements tasks.Store: fn runs in a transaction carried by its
// ctx, or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Tasks) InTx(ctx context.Context, fn func(context.Context, tasks.Store) error) error {
	return s.db.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// Emit implements tasks.Store.
func (s *Tasks) Emit(ctx context.Context, e tasks.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("assistant/postgres: Emit outside InTx")
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(e.Topic(), e.Type(), payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// EraseTasksOf implements tasks.Store.
func (s *Tasks) EraseTasksOf(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteTasksOf(ctx, userID)
}

// InsertAssistantTask implements tasks.Store: a recurring task its person
// set (PersonSet) by the api's own query, any other as the work role may.
func (s *Tasks) InsertAssistantTask(ctx context.Context, t tasks.AssistantTask) error {
	var repeat *string
	if t.Repeat != "" {
		repeat = new(string(t.Repeat))
	}
	if t.PersonSet {
		return s.q(ctx).InsertPersonTask(ctx, gen.InsertPersonTaskParams{
			ID: t.ID, AssistantID: t.AssistantID, UserID: t.UserID, ChannelID: nullable(t.ChannelID), Instruction: t.Instruction,
			RunAt: timePtr(t.RunAt), Repeat: repeat, TimeZone: t.TimeZone, CreatedAt: t.CreatedAt,
			AgentDepth: safecast.IntToInt16(t.AgentDepth), KeyID: nullable(t.KeyID),
		})
	}
	return s.q(ctx).InsertAssistantTask(ctx, gen.InsertAssistantTaskParams{
		ID: t.ID, Kind: string(t.Kind), AssistantID: t.AssistantID, UserID: t.UserID, ChannelID: nullable(t.ChannelID),
		ThreadRootID: nullable(t.ThreadRootID), Asked: string(t.Asked), Instruction: t.Instruction, RunAt: timePtr(t.RunAt),
		Depth:  safecast.IntToInt16(t.Depth),
		Repeat: repeat, TimeZone: t.TimeZone, ReplyID: nullable(t.ReplyID), ServerID: nullable(t.ServerID), Tool: t.Tool,
		RemoteID: t.RemoteID, Status: t.Status, CreatedAt: t.CreatedAt, AgentDepth: safecast.IntToInt16(t.AgentDepth),
		Guests: t.Guests, KeyID: nullable(t.KeyID), SetByRun: nullable(t.SetByRun), ConfirmedBy: nullable(t.ConfirmedBy),
	})
}

// AssistantTask implements tasks.Store.
func (s *Tasks) AssistantTask(ctx context.Context, id uuid.UUID) (tasks.AssistantTask, error) {
	row, err := s.q(ctx).AssistantTask(ctx, id)
	return toTask(row), taskErr(err)
}

// AssistantTaskForUpdate implements tasks.Store.
func (s *Tasks) AssistantTaskForUpdate(ctx context.Context, id uuid.UUID) (tasks.AssistantTask, error) {
	row, err := s.q(ctx).AssistantTaskForUpdate(ctx, id)
	return toTask(row), taskErr(err)
}

// UpdateAssistantTask implements tasks.Store.
func (s *Tasks) UpdateAssistantTask(ctx context.Context, t tasks.AssistantTask) error {
	return found(s.q(ctx).UpdateAssistantTask(ctx, gen.UpdateAssistantTaskParams{
		ID: t.ID, RunAt: timePtr(t.RunAt), AttemptID: nullable(t.AttemptID), ClaimedUntil: timePtr(t.ClaimedUntil),
		Status: t.Status, Canceled: t.Canceled,
	}))
}

// SetAssistantTaskStatus implements tasks.Store.
func (s *Tasks) SetAssistantTaskStatus(ctx context.Context, id uuid.UUID, status string) error {
	return found(s.q(ctx).SetAssistantTaskStatus(ctx, gen.SetAssistantTaskStatusParams{ID: id, Status: status}))
}

// DeleteAssistantTask implements tasks.Store.
func (s *Tasks) DeleteAssistantTask(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteAssistantTask(ctx, id)
}

// AssistantTasksOf implements tasks.Store.
func (s *Tasks) AssistantTasksOf(ctx context.Context, userID, assistantID, after uuid.UUID, limit int) ([]tasks.AssistantTask, error) {
	rows, err := s.q(ctx).AssistantTasksOf(ctx, gen.AssistantTasksOfParams{
		After: after, AssistantID: assistantID, UserID: userID, RowLimit: safecast.IntToInt32(max(limit, 0)),
	})
	return toTasks(rows), err
}

// CountAssistantTasksOf implements tasks.Store.
func (s *Tasks) CountAssistantTasksOf(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountAssistantTasksOf(ctx, userID)
	return int(n), err
}

// CountAssistantTasksBy implements tasks.Store.
func (s *Tasks) CountAssistantTasksBy(ctx context.Context, assistantID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountAssistantTasksBy(ctx, assistantID)
	return int(n), err
}

// ClaimAssistantTask implements tasks.Store.
func (s *Tasks) ClaimAssistantTask(ctx context.Context, lease time.Duration, newID uuid.UUID) (tasks.AssistantTask, error) {
	row, err := s.q(ctx).ClaimAssistantTask(ctx, gen.ClaimAssistantTaskParams{NewID: newID, LeaseSeconds: lease.Seconds()})
	return toTask(row), taskErr(err)
}

func toTasks(rows []gen.AssistantTask) []tasks.AssistantTask {
	out := make([]tasks.AssistantTask, len(rows))
	for i, r := range rows {
		out[i] = toTask(r)
	}
	return out
}

func toTask(r gen.AssistantTask) tasks.AssistantTask {
	t := tasks.AssistantTask{
		ID: r.ID, Kind: tasks.TaskKind(r.Kind), AssistantID: r.AssistantID, UserID: r.UserID, ChannelID: maybe.Value(r.ChannelID),
		ThreadRootID: maybe.Value(r.ThreadRootID), Asked: chat.Asking(r.Asked), Instruction: r.Instruction, Depth: int(r.Depth), RunAt: maybe.Value(r.RunAt),
		TimeZone: r.TimeZone, AttemptID: maybe.Value(r.AttemptID), ClaimedUntil: maybe.Value(r.ClaimedUntil), ReplyID: maybe.Value(r.ReplyID),
		ServerID: maybe.Value(r.ServerID), Tool: r.Tool, RemoteID: r.RemoteID, Status: r.Status, Canceled: r.Canceled, CreatedAt: r.CreatedAt,
		AgentDepth: int(r.AgentDepth), Guests: r.Guests, KeyID: maybe.Value(r.KeyID), SetByRun: maybe.Value(r.SetByRun), PersonSet: r.PersonSet,
		ConfirmedBy: maybe.Value(r.ConfirmedBy), Copied: r.CopiedAt != nil,
	}
	if r.Repeat != nil {
		t.Repeat = tasks.Repeat(*r.Repeat)
	}
	return t
}

// LongJobsBefore implements tasks.Store.
func (s *Tasks) LongJobsBefore(ctx context.Context, before time.Time, after tasks.LongJobCursor, limit int) ([]tasks.AssistantTask, error) {
	rows, err := s.q(ctx).LongJobsBefore(ctx, gen.LongJobsBeforeParams{
		Before: before, AfterCreatedAt: after.CreatedAt, AfterID: after.ID, RowLimit: safecast.IntToInt32(max(limit, 0)),
	})
	return toTasks(rows), err
}

func taskErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return assistant.ErrNotFound
	}
	return err
}

// timePtr and timeOf map the zero time to NULL and back.

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

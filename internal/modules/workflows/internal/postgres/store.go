// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the workflows module's workflows and versions in
// its PostgreSQL schema "workflows", through the queries sqlc generates
// into gen. Each change's event goes into rho-kit's outbox in the
// change's transaction.
package postgres

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the schema
// (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("workflows/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements workflows.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
	queue  Queue
	audit  workflows.Audit
}

// Queue enqueues the module's jobs in a transaction: a run's next step,
// and the retirement of a workflow's account; internal/jobs
// implements it.
type Queue interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error
	RetireTx(ctx context.Context, tx pgx.Tx, accountID, workflowID uuid.UUID) error
}

// NewStore returns a store on pool that writes events through events and
// enqueues runs' jobs on queue.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer, queue Queue, audit workflows.Audit) *Store {
	return &Store{pool: pool, events: events, queue: queue, audit: audit}
}

var _ workflows.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// inTx runs fn in a transaction that writes evs with it.
func (s *Store) inTx(ctx context.Context, fn func(q *gen.Queries) error, evs ...workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := fn(s.q(ctx)); err != nil {
			return err
		}
		for _, ev := range evs {
			if err := writeChanged(ctx, s.events, ev); err != nil {
				return err
			}
			if err := s.notify(ctx, ev.Notices); err != nil {
				return err
			}
		}
		return nil
	})
}

// writeChanged writes ev for the channel's screens and, for a workflow's
// change, the admins' overview's event, in the change's transaction.
func writeChanged(ctx context.Context, events *outbox.Writer, ev workflows.Event) error {
	for _, one := range ev.Each() {
		payload, err := one.Payload()
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		if err := events.Write(ctx, outbox.Live(one.Topic(), workflows.EventChanged, payload)); err != nil {
			return fmt.Errorf("write event: %w", err)
		}
	}
	if ev.WorkflowID == (uuid.UUID{}) {
		return nil
	}
	overview, err := workflows.OverviewPayload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := events.Write(ctx, outbox.Live(identity.AdminsTopic, workflows.EventOverviewChanged, overview)); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// Workflows implements workflows.Store.
func (s *Store) Workflows(ctx context.Context, channelID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).ChannelWorkflows(ctx, channelID)
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// All implements workflows.Store.
func (s *Store) All(ctx context.Context, after uuid.UUID, limit int) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).AllWorkflows(ctx, gen.AllWorkflowsParams{After: after, MaxWorkflows: safecast.IntToInt32(limit)})
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// Workflow implements workflows.Store.
func (s *Store) Workflow(ctx context.Context, id uuid.UUID) (workflows.Workflow, error) {
	r, err := s.q(ctx).Workflow(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	return toWorkflow(r), err
}

// Insert implements workflows.Store: it counts the channel's workflows and
// adds w under the channel's lock, so two at once cannot pass limit.
func (s *Store) Insert(ctx context.Context, w workflows.Workflow, limit int, ev workflows.Event) error {
	return s.inTx(ctx, func(q *gen.Queries) error {
		if err := q.LockChannelWorkflows(ctx, w.ChannelID); err != nil {
			return err
		}
		n, err := q.CountChannelWorkflows(ctx, w.ChannelID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return fmt.Errorf("%w: a channel holds at most %d workflows", workflows.ErrConflict, limit)
		}
		err = q.InsertWorkflow(ctx, gen.InsertWorkflowParams{
			ID: w.ID, Scope: string(w.Scope), ChannelID: w.ChannelID, OwnerID: nullable(w.OwnerID), Name: w.Name,
			Enabled: w.Enabled, Version: safecast.IntToInt32(w.Version), CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
			LabelID: nullable(w.LabelID), AccountID: nullable(w.AccountID),
		})
		if err != nil {
			return nameTaken(err)
		}
		return q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Definition: w.Definition,
			CreatedBy: nullable(cmp.Or(w.WrittenBy, w.OwnerID)), CreatedAt: w.CreatedAt,
		})
	}, ev)
}

// Labeled implements workflows.Store.
func (s *Store) Labeled(ctx context.Context, labelIDs []uuid.UUID, channelID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).LabeledWorkflows(ctx, gen.LabeledWorkflowsParams{ChannelID: channelID, LabelIds: nonNil(labelIDs)})
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		w := toWorkflow(gen.WorkflowRow{
			ID: r.ID, Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: r.OwnerID, Name: r.Name, Enabled: r.Enabled,
			Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Definition: r.Definition, AccountID: r.AccountID,
			Autonomy: r.Autonomy, PausedReason: &r.PausedReason, LabelID: r.LabelID,
		})
		if r.PausedHere {
			w.Enabled, w.PausedReason = false, r.PausedReason
		}
		out[i] = w
	}
	return out, err
}

// PauseIn implements workflows.Store.
func (s *Store) PauseIn(ctx context.Context, workflowID, channelID uuid.UUID, reason string, at time.Time, ev workflows.Event) (bool, error) {
	paused := false
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		n, err := s.q(ctx).PauseInChannel(ctx, gen.PauseInChannelParams{
			WorkflowID: workflowID, ChannelID: channelID, Reason: reason, PausedAt: at,
		})
		if paused = n == 1; err != nil || !paused {
			return err
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, ev)
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23503" {
		return false, nil // the workflow went meanwhile
	}
	return paused, err
}

// Resume implements workflows.Store.
func (s *Store) Resume(ctx context.Context, workflowID uuid.UUID, at time.Time) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		channels, err := q.ResumeChannels(ctx, workflowID)
		if err != nil {
			return err
		}
		if err := q.MarkEnabled(ctx, gen.MarkEnabledParams{ID: workflowID, At: at}); err != nil {
			return err
		}
		evs := make([]workflows.Event, len(channels))
		for i, id := range channels {
			evs[i] = workflows.Event{ChannelID: id, WorkflowID: workflowID}
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, evs...)
	})
}

// PausedIn implements workflows.Store.
func (s *Store) PausedIn(ctx context.Context, workflowID, channelID uuid.UUID) (bool, error) {
	return s.q(ctx).PausedIn(ctx, gen.PausedInParams{WorkflowID: workflowID, ChannelID: channelID})
}

// PausedChannels implements workflows.Store.
func (s *Store) PausedChannels(ctx context.Context, workflowIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	rows, err := s.q(ctx).PausedChannels(ctx, nonNil(workflowIDs))
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.WorkflowID] = int(r.Channels)
	}
	return out, err
}

// Update implements workflows.Store: it locks the workflow and changes it
// only from the state read, so two editors, or an editor and an erasure,
// do not overwrite each other. It takes the workflow's runs lock first,
// as everything that moves its runs does, since a new owner ends the
// runs of other versions.
func (s *Store) Update(ctx context.Context, w, read workflows.Workflow, newVersion bool, by uuid.UUID, ev workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, w.ID); err != nil {
			return err
		}
		return s.inTx(ctx, func(q *gen.Queries) error {
			at, err := q.WorkflowForUpdate(ctx, w.ID)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return workflows.ErrNotFound
			case err != nil:
				return err
			case int(at.Version) != read.Version || at.Enabled != read.Enabled || orZero(at.OwnerID) != read.OwnerID || at.Name != read.Name ||
				identity.Autonomy(at.Autonomy) != autonomyOf(read):
				return workflows.ErrStale
			}
			err = q.UpdateWorkflow(ctx, gen.UpdateWorkflowParams{
				ID: w.ID, OwnerID: nullable(w.OwnerID), Name: w.Name, Enabled: w.Enabled,
				Version: safecast.IntToInt32(w.Version), UpdatedAt: w.UpdatedAt, Autonomy: string(autonomyOf(w)),
				PausedReason: maybe.Of(w.PausedReason),
			})
			if err != nil {
				return nameTaken(err)
			}
			if newVersion {
				err = q.InsertVersion(ctx, gen.InsertVersionParams{
					WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Definition: w.Definition,
					CreatedBy: nullable(by), CreatedAt: w.UpdatedAt,
				})
				if err != nil {
					return err
				}
			}
			if w.OwnerID == read.OwnerID {
				return nil
			}
			return s.endOtherVersions(ctx, q, w)
		}, ev)
	})
}

// endOtherVersions fails the open runs of w's other versions, now that w
// has a new owner, and starts as many queued runs of its current version
// as places among the runs at once came free. A workspace workflow has
// no owner to change (Service.nextOf), so its runs, and with them its
// account's leaving (runs.ended), never end here.
func (s *Store) endOtherVersions(ctx context.Context, q *gen.Queries, w workflows.Workflow) error {
	rows, err := q.EndOtherVersions(ctx, gen.EndOtherVersionsParams{
		WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Error: workflows.ErrorOwnerChanged, At: w.UpdatedAt,
	})
	if err != nil {
		return err
	}
	var freed []uuid.UUID
	for _, r := range rows {
		if err := s.writeRunEvent(ctx, workflows.RunEvent{ChannelID: r.ChannelID, WorkflowID: r.WorkflowID, RunID: r.ID}); err != nil {
			return err
		}
		if holdsPlace(workflows.RunState(r.Was)) {
			freed = append(freed, r.ChannelID)
		}
	}
	for _, channelID := range freed {
		if err := s.startQueued(ctx, q, w.ID, channelID, w.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

// Delete implements workflows.Store; the versions and runs go with the
// workflow, and its account's retirement is enqueued with the delete.
// It takes the workflow's runs lock before the row and the cascade lock
// anything, as a move of its runs does, so the two never wait on each
// other's rows.
func (s *Store) Delete(ctx context.Context, id uuid.UUID, ev workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).LockWorkflowRuns(ctx, id); err != nil {
			return err
		}
		return s.inTx(ctx, func(q *gen.Queries) error {
			account, err := q.DeleteWorkflow(ctx, id)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return workflows.ErrNotFound
			case err != nil || account == nil:
				return err
			}
			tx, _ := pgxbackend.TxFromContext(ctx)
			return s.queue.RetireTx(ctx, tx, *account, id)
		}, ev)
	})
}

// Versions implements workflows.Store.
func (s *Store) Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]workflows.Version, error) {
	rows, err := s.q(ctx).Versions(ctx, gen.VersionsParams{
		WorkflowID: id, Before: safecast.IntToInt32(before), Limit: safecast.IntToInt32(max(limit, 1)),
	})
	out := make([]workflows.Version, len(rows))
	for i, r := range rows {
		out[i] = workflows.Version{Number: int(r.Version), Definition: r.Definition, CreatedBy: orZero(r.CreatedBy), CreatedAt: r.CreatedAt}
	}
	return out, err
}

func toWorkflow(r gen.WorkflowRow) workflows.Workflow {
	return workflows.Stored(workflows.Workflow{
		ID: r.ID, Scope: workflows.Scope(r.Scope), ChannelID: r.ChannelID, OwnerID: orZero(r.OwnerID), Name: r.Name,
		Enabled: r.Enabled, Version: int(r.Version), Definition: r.Definition, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		AccountID: orZero(r.AccountID), Autonomy: identity.Autonomy(r.Autonomy), PausedReason: maybe.Value(r.PausedReason),
		LabelID: orZero(r.LabelID),
	})
}

// autonomyOf is w's autonomy as the column holds it: act unless it says
// propose, as for a row the release before wrote.
func autonomyOf(w workflows.Workflow) identity.Autonomy {
	return cmp.Or(w.Autonomy, identity.AutonomyAct)
}

// nameTaken is the unique name of a channel's workflows as a conflict.
func nameTaken(err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return workflows.ErrNameTaken
	}
	return err
}

func nullable(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func orZero(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}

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
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := events.Write(ctx, outbox.Live(ev.Topic(), workflows.EventChanged, payload)); err != nil {
		return fmt.Errorf("write event: %w", err)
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
		})
		if err != nil {
			return nameTaken(err)
		}
		return q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Definition: w.Definition,
			CreatedBy: nullable(w.OwnerID), CreatedAt: w.CreatedAt,
		})
	}, ev)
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
				return fmt.Errorf("%w: version: the workflow changed meanwhile; read it again", workflows.ErrConflict)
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
// as places among the runs at once came free.
func (s *Store) endOtherVersions(ctx context.Context, q *gen.Queries, w workflows.Workflow) error {
	rows, err := q.EndOtherVersions(ctx, gen.EndOtherVersionsParams{
		WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Error: workflows.ErrorOwnerChanged, At: w.UpdatedAt,
	})
	if err != nil {
		return err
	}
	freed := 0
	for _, r := range rows {
		if err := s.writeRunEvent(ctx, workflows.RunEvent{ChannelID: r.ChannelID, WorkflowID: r.WorkflowID, RunID: r.ID}); err != nil {
			return err
		}
		if holdsPlace(workflows.RunState(r.Was)) {
			freed++
		}
	}
	for range freed {
		if err := s.startQueued(ctx, q, w.ID, w.UpdatedAt); err != nil {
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

// OwnedBy implements workflows.Store.
func (s *Store) OwnedBy(ctx context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).OwnedWorkflows(ctx, &userID)
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// VersionsBy implements workflows.Store.
func (s *Store) VersionsBy(ctx context.Context, userID uuid.UUID) ([]workflows.WrittenVersion, error) {
	rows, err := s.q(ctx).VersionsBy(ctx, &userID)
	out := make([]workflows.WrittenVersion, len(rows))
	for i, r := range rows {
		out[i] = workflows.WrittenVersion{WorkflowID: r.WorkflowID, Number: int(r.Version), CreatedAt: r.CreatedAt}
	}
	return out, err
}

// unname takes an erased person's id off the versions they wrote, the
// policy and the channels' limits they set.
func unname(ctx context.Context, q *gen.Queries, userID uuid.UUID) error {
	if err := q.UnnameVersions(ctx, &userID); err != nil {
		return err
	}
	if err := q.UnnamePolicy(ctx, &userID); err != nil {
		return err
	}
	return q.UnnameChannelLimits(ctx, &userID)
}

// ErasePerson implements workflows.Store: the pause, the unnaming and
// every changed workflow's event commit together. It first takes the
// runs lock of every workflow it changes, in the order of their ids, as
// a move of their runs takes it before any row.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time) ([]workflows.Workflow, error) {
	var paused []workflows.Workflow
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		ids, err := q.WorkflowsOfPerson(ctx, userID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := q.LockWorkflowRuns(ctx, id); err != nil {
				return err
			}
		}
		rows, err := q.PauseOwned(ctx, gen.PauseOwnedParams{OwnerID: &userID, At: at})
		if err != nil {
			return err
		}
		var evs []workflows.Event
		for _, r := range rows {
			// Each lost its owner, which the channel's list shows.
			evs = append(evs, workflows.Event{ChannelID: r.ChannelID, WorkflowID: r.ID})
			if !r.WasEnabled {
				continue // it did not run: nothing paused to audit
			}
			paused = append(paused, workflows.Workflow{ID: r.ID, ChannelID: r.ChannelID, Scope: workflows.ScopeChannel})
		}
		if err := unname(ctx, q, userID); err != nil {
			return err
		}
		if err := q.EraseRunsOf(ctx, gen.EraseRunsOfParams{UserID: userID, At: at}); err != nil {
			return err
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, evs...)
	})
	return paused, err
}

func toWorkflow(r gen.WorkflowRow) workflows.Workflow {
	return workflows.Stored(workflows.Workflow{
		ID: r.ID, Scope: workflows.Scope(r.Scope), ChannelID: r.ChannelID, OwnerID: orZero(r.OwnerID), Name: r.Name,
		Enabled: r.Enabled, Version: int(r.Version), Definition: r.Definition, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		AccountID: orZero(r.AccountID), Autonomy: identity.Autonomy(r.Autonomy), PausedReason: maybe.Value(r.PausedReason),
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
		return fmt.Errorf("%w: name: the channel has a workflow of this name", workflows.ErrConflict)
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

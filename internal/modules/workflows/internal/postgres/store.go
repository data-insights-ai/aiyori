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
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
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
			if err := s.tell(ctx, ev); err != nil {
				return err
			}
		}
		return nil
	})
}

// InTx implements workflows.Store: the transaction is carried by ctx, on
// the pool every module's store shares.
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).LockHolds(ctx); err != nil {
			return err
		}
		return fn(ctx)
	})
}

// tell writes ev in ctx's transaction: the lists' event, its notices
// and, for a review, the person's Waiting for you.
func (s *Store) tell(ctx context.Context, ev workflows.Event) error {
	if err := writeChanged(ctx, s.events, ev); err != nil {
		return err
	}
	if err := s.notify(ctx, ev.Notices); err != nil {
		return err
	}
	if !ev.Review {
		return nil
	}
	return s.tellChanged(ctx, ev.WorkflowID, []uuid.UUID{ev.PersonID})
}

// writeCommandsChanged tells every composer that its menu may have
// changed (module.SlashCommandsChanged), without ids.
func writeCommandsChanged(ctx context.Context, events *outbox.Writer) error {
	payload, err := json.Marshal(map[string]string{"type": module.SlashCommandsChanged})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := events.Write(ctx, outbox.Live(chat.PublicChannels, module.SlashCommandsChanged, payload)); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// writeChanged writes ev for the channel's screens and, for a workflow's
// change, the admins' overview's event, in the change's transaction. A
// person's own workflow is no admin's: only its person hears of it.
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
	if ev.Commands {
		if err := writeCommandsChanged(ctx, events); err != nil {
			return err
		}
	}
	if ev.WorkflowID == (uuid.UUID{}) || ev.PersonID != (uuid.UUID{}) {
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

// Insert implements workflows.Store: it counts the channel's (or the
// person's) workflows and adds w under its lock, so two at once cannot pass limit.
func (s *Store) Insert(ctx context.Context, w workflows.Workflow, limit int, ev workflows.Event) error {
	return s.inTx(ctx, func(q *gen.Queries) error {
		ownerID, personID := rowOwner(w)
		n, err := countHeld(ctx, q, w)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return fmt.Errorf("%w: a channel or a person holds at most %d workflows", workflows.ErrConflict, limit)
		}
		err = q.InsertWorkflow(ctx, gen.InsertWorkflowParams{
			ID: w.ID, Scope: string(w.Scope), ChannelID: rowChannel(w), OwnerID: ownerID, PersonID: personID, Name: w.Name,
			Enabled: w.Enabled, Version: safecast.IntToInt32(w.Version), CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
			LabelID: nullable(w.LabelID), AccountID: nullable(w.AccountID),
		})
		if err != nil {
			return nameTaken(err)
		}
		err = q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: safecast.IntToInt32(w.Version), Definition: w.Definition,
			CreatedBy: nullable(cmp.Or(w.WrittenBy, w.OwnerID)), CreatedAt: w.CreatedAt,
		})
		if err != nil {
			return err
		}
		return setEnabler(ctx, q, w, cmp.Or(w.WrittenBy, w.OwnerID), w.CreatedAt)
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
			case int(at.Version) != read.Version || at.Enabled != read.Enabled || ownerOf(read, at.OwnerID) != read.OwnerID || at.Name != read.Name ||
				identity.Autonomy(at.Autonomy) != autonomyOf(read):
				return workflows.ErrStale
			}
			err = q.UpdateWorkflow(ctx, gen.UpdateWorkflowParams{
				ID: w.ID, OwnerID: ownerIDOf(w), Name: w.Name, Enabled: w.Enabled,
				Version: safecast.IntToInt32(w.Version), UpdatedAt: w.UpdatedAt, Autonomy: string(autonomyOf(w)),
				PausedReason: maybe.Of(w.PausedReason),
				NewVersion:   newVersion,
			})
			if err != nil {
				return nameTaken(err)
			}
			if err := s.saveVersion(ctx, q, w, newVersion, by, ev.Enables); err != nil {
				return err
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
	w := workflows.Stored(workflows.Workflow{
		ID: r.ID, Scope: workflows.Scope(r.Scope), ChannelID: r.ChannelID, OwnerID: orZero(r.OwnerID), Name: r.Name,
		Enabled: r.Enabled, Version: int(r.Version), Definition: r.Definition, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		AccountID: orZero(r.AccountID), Autonomy: identity.Autonomy(r.Autonomy), PausedReason: maybe.Value(r.PausedReason),
		LabelID: orZero(r.LabelID), CopyLimits: r.CopyLimits,
	})
	if w.Personal() {
		// A person's workflow has its person in person_id, not owner_id,
		// and no channel.
		w.OwnerID, w.ChannelID = orZero(r.PersonID), uuid.UUID{}
	}
	return w
}

// rowOwner is w's owner_id and person_id as the row holds them: a
// person's workflow has its person in person_id and no owner_id, as
// the release before wants an owner for all that runs and so leaves it
// alone (migration 00021).
func rowOwner(w workflows.Workflow) (ownerID, personID *uuid.UUID) {
	if w.Personal() {
		return nil, nullable(w.OwnerID)
	}
	return nullable(w.OwnerID), nil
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

// ownerOf is the owner a row with owner_id holds for w: a person's
// workflow's is its person, in person_id.
func ownerOf(w workflows.Workflow, ownerID *uuid.UUID) uuid.UUID {
	if w.Personal() {
		return w.OwnerID
	}
	return orZero(ownerID)
}

// ownerIDOf is w's owner_id as the row holds it.
func ownerIDOf(w workflows.Workflow) *uuid.UUID {
	id, _ := rowOwner(w)
	return id
}

// countHeld takes the lock of what holds w (its channel, the workspace's
// channel zero or its person) and counts the workflows held there.
func countHeld(ctx context.Context, q *gen.Queries, w workflows.Workflow) (int64, error) {
	holder := w.ChannelID
	if w.Personal() {
		holder = w.OwnerID
	}
	if err := q.LockChannelWorkflows(ctx, holder); err != nil {
		return 0, err
	}
	if w.Personal() {
		return q.CountPersonWorkflows(ctx, &holder)
	}
	return q.CountChannelWorkflows(ctx, gen.CountChannelWorkflowsParams{ChannelID: holder, Scope: string(w.Scope)})
}

// rowChannel is w's channel_id as the row holds it: a person's own
// workflow has its person there, as the column is never NULL and no
// channel has that id, so the release before finds no channel for it
// and so neither lists, reads, changes, runs nor counts it (migration
// 00021). Not the zero uuid, the workspace workflows'.
func rowChannel(w workflows.Workflow) uuid.UUID {
	if w.Personal() {
		return w.OwnerID
	}
	return w.ChannelID
}

// runChannel is r's channel_id as the row holds it: a person's own
// workflow's run has its person there, as its workflow does.
func runChannel(r workflows.Run) uuid.UUID {
	if r.PersonID != (uuid.UUID{}) {
		return r.PersonID
	}
	return r.ChannelID
}

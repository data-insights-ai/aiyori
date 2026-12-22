// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the imports module's data in its PostgreSQL
// schema "imports", through the queries sqlc generates into gen. Events
// go into rho-kit's outbox and the next step of a run onto River in the
// transaction of its change.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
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
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api's and the work role's logins may do in the
// schema, their part of internal/app/migrations/rights.txt and
// rights-work.txt (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("imports/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Queue inserts the job of a run's next step in a transaction.
type Queue interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error
}

// Store implements imports.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
	queue  Queue
}

// Option changes a Store.
type Option func(*Store)

// NewStore returns a store on pool that writes events through events and
// queues steps on queue.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer, queue Queue, opts ...Option) *Store {
	s := &Store{pool: pool, events: events, queue: queue}
	for _, o := range opts {
		o(s)
	}
	return s
}

var _ imports.Store = (*Store)(nil)

// InTx implements imports.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, imports.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Updated implements imports.Store: import.updated for the admins, with
// the import's id only. The relay lists them after the commit
// (identity.AdminsTopic): asking identity here would wait for a second
// connection of the pool while this transaction holds one.
func (s *Store) Updated(ctx context.Context, runID uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("imports/postgres: Updated outside InTx")
	}
	payload, err := json.Marshal(struct {
		Type     string    `json:"type"`
		ImportID uuid.UUID `json:"importId"`
	}{imports.EventUpdated, runID})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(identity.AdminsTopic, imports.EventUpdated, payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// Enqueue implements imports.Store.
func (s *Store) Enqueue(ctx context.Context, runID uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("imports/postgres: Enqueue outside InTx")
	}
	return s.queue.EnqueueTx(ctx, txOf(ctx), runID)
}

// InsertRun implements imports.Store.
func (s *Store) InsertRun(ctx context.Context, r imports.Run) error {
	err := s.q(ctx).InsertRun(ctx, gen.InsertRunParams{
		ID: r.ID, State: string(r.State), Failure: string(r.Failure), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, CreatedBy: r.CreatedBy,
		ArchiveSize: r.ArchiveSize, Archived: r.Archived,
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return imports.ErrConflict // runs_one_archive: another import holds an archive
	}
	return err
}

// Run implements imports.Store.
func (s *Store) Run(ctx context.Context, id uuid.UUID) (imports.Run, error) {
	row, err := s.q(ctx).Run(ctx, id)
	if err != nil {
		return imports.Run{}, mapErr(err)
	}
	return toRun(row)
}

// RunForUpdate implements imports.Store.
func (s *Store) RunForUpdate(ctx context.Context, id uuid.UUID) (imports.Run, error) {
	row, err := s.q(ctx).RunForUpdate(ctx, id)
	if err != nil {
		return imports.Run{}, mapErr(err)
	}
	return toRun(row)
}

// Runs implements imports.Store.
func (s *Store) Runs(ctx context.Context, before uuid.UUID, limit int) ([]imports.Run, error) {
	rows, err := s.q(ctx).Runs(ctx, gen.RunsParams{ID: before, Limit: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// ArchivesBefore implements imports.Store.
func (s *Store) ArchivesBefore(ctx context.Context, t time.Time) ([]imports.Run, error) {
	rows, err := s.q(ctx).ArchivesBefore(ctx, t)
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// SaveRun implements imports.Store.
func (s *Store) SaveRun(ctx context.Context, r imports.Run) error {
	teams, err := json.Marshal(r.Teams)
	if err != nil {
		return err
	}
	bots, err := json.Marshal(r.Bots)
	if err != nil {
		return err
	}
	counts, err := json.Marshal(r.Counts)
	if err != nil {
		return err
	}
	confirmed := r.ConfirmedBots
	if confirmed == nil {
		confirmed = []string{}
	}
	return one(s.q(ctx).SaveRun(ctx, gen.SaveRunParams{
		ID: r.ID, State: string(r.State), Failure: string(r.Failure), UpdatedAt: r.UpdatedAt, FinishedAt: r.FinishedAt,
		Archived: r.Archived, Teams: teams, Bots: bots, Team: r.Team, ConfirmedBots: confirmed,
		LinesDone: safecast.IntToInt32(r.LinesDone), LinesTotal: safecast.IntToInt32(r.LinesTotal), Counts: counts, CreatedBy: r.CreatedBy,
		ArchiveSize: r.ArchiveSize, JsonlSize: r.JSONLSize, JsonlCopied: r.JSONLCopied, LineOffset: r.Offset,
	}))
}

// DeleteRun implements imports.Store.
func (s *Store) DeleteRun(ctx context.Context, id uuid.UUID) error {
	return one(s.q(ctx).DeleteRun(ctx, id))
}

// Uploading implements imports.Store.
func (s *Store) Uploading(ctx context.Context, id uuid.UUID, at time.Time) error {
	return one(s.q(ctx).Uploading(ctx, gen.UploadingParams{ID: id, UpdatedAt: at}))
}

// AddProblems implements imports.Store.
func (s *Store) AddProblems(ctx context.Context, runID uuid.UUID, ps []imports.Problem) (int, error) {
	added := 0
	for _, p := range ps {
		problem := gen.AddProblemParams{RunID: runID, Line: safecast.IntToInt32(p.Line), Reason: string(p.Reason), Name: p.Name}
		n, err := s.q(ctx).AddProblem(ctx, problem)
		if err != nil {
			return added, err
		}
		added += int(n)
	}
	return added, nil
}

// Problems implements imports.Store.
func (s *Store) Problems(ctx context.Context, runID uuid.UUID, limit int) ([]imports.Problem, error) {
	rows, err := s.q(ctx).Problems(ctx, gen.ProblemsParams{RunID: runID, Limit: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]imports.Problem, len(rows))
	for i, r := range rows {
		out[i] = imports.Problem{Line: int(r.Line), Reason: imports.Skip(r.Reason), Name: r.Name}
	}
	return out, nil
}

// Objects implements imports.Store.
func (s *Store) Objects(ctx context.Context, namespace, kind string, keys []string) (map[string]uuid.UUID, error) {
	rows, err := s.q(ctx).Objects(ctx, gen.ObjectsParams{Namespace: namespace, Kind: kind, Keys: keys})
	if err != nil {
		return nil, err
	}
	out := make(map[string]uuid.UUID, len(rows))
	for _, r := range rows {
		out[r.SourceKey] = r.TargetID
	}
	return out, nil
}

// PutObject implements imports.Store.
func (s *Store) PutObject(ctx context.Context, o imports.Object) error {
	return s.q(ctx).PutObject(ctx, gen.PutObjectParams{Namespace: o.Namespace, Kind: o.Kind, SourceKey: o.Key, TargetID: o.TargetID, RunID: o.RunID})
}

// Targets implements imports.Store.
func (s *Store) Targets(ctx context.Context, namespace string, kinds []string) ([]uuid.UUID, error) {
	return s.q(ctx).Targets(ctx, gen.TargetsParams{Namespace: namespace, Kinds: kinds})
}

// ObjectsOf implements imports.Store.
func (s *Store) ObjectsOf(ctx context.Context, targetID uuid.UUID) ([]imports.Object, error) {
	rows, err := s.q(ctx).ObjectsOf(ctx, targetID)
	if err != nil {
		return nil, err
	}
	out := make([]imports.Object, len(rows))
	for i, r := range rows {
		out[i] = imports.Object{Namespace: r.Namespace, Kind: r.Kind, Key: r.SourceKey, TargetID: r.TargetID, RunID: r.RunID}
	}
	return out, nil
}

// ForgetTarget implements imports.Store: the account's objects, the
// people of runs mapped to it and its hints.
func (s *Store) ForgetTarget(ctx context.Context, targetID uuid.UUID) error {
	return errors.Join(
		s.q(ctx).ForgetTarget(ctx, targetID), s.q(ctx).ForgetGivenBy(ctx, targetID),
		s.q(ctx).ForgetPeopleTarget(ctx, &targetID), s.q(ctx).ForgetPeopleHint(ctx, &targetID),
	)
}

// ForgetCreator implements imports.Store.
func (s *Store) ForgetCreator(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).ForgetCreator(ctx, &userID)
}

func toRuns(rows []gen.ImportsRun) ([]imports.Run, error) {
	out := make([]imports.Run, len(rows))
	for i, row := range rows {
		r, err := toRun(row)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

func toRun(row gen.ImportsRun) (imports.Run, error) {
	r := imports.Run{
		ID: row.ID, State: imports.State(row.State), Failure: imports.Failure(row.Failure), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		CreatedBy: row.CreatedBy, FinishedAt: row.FinishedAt, ArchiveSize: row.ArchiveSize, Archived: row.Archived, Team: row.Team,
		JSONLSize: row.JsonlSize, JSONLCopied: row.JsonlCopied, Offset: row.LineOffset,
		ConfirmedBots: row.ConfirmedBots, LinesDone: int(row.LinesDone), LinesTotal: int(row.LinesTotal),
	}
	if err := errors.Join(json.Unmarshal(row.Teams, &r.Teams), json.Unmarshal(row.Bots, &r.Bots), unmarshalCounts(row.Counts, &r.Counts)); err != nil {
		return imports.Run{}, fmt.Errorf("decode import %s: %w", row.ID, err)
	}
	return r, nil
}

func unmarshalCounts(raw []byte, c *imports.Counts) error {
	if len(raw) == 0 || string(raw) == "{}" {
		return nil
	}
	return json.Unmarshal(raw, c)
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return imports.ErrNotFound
	}
	return err
}

func one(rows int64, err error) error {
	if err != nil {
		return err
	}
	if rows == 0 {
		return imports.ErrNotFound
	}
	return nil
}

// txOf is ctx's transaction, which River's InsertTx takes; nil outside
// one, which River refuses.
func txOf(ctx context.Context) pgx.Tx {
	tx, _ := pgxbackend.TxFromContext(ctx)
	return tx
}

// RunObjects implements imports.Store.
func (s *Store) RunObjects(ctx context.Context, namespace, kind string, runID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).RunObjects(ctx, gen.RunObjectsParams{Namespace: namespace, Kind: kind, RunID: runID})
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the datasets module's data in its PostgreSQL
// schema "datasets", through the queries sqlc generates into gen.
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

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/postgres/gen"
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
		panic("datasets/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements datasets.Store. Events go into the outbox in the same
// transaction, so a rolled-back change sends nothing.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ datasets.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// tx is q for what only a transaction may do.
func (s *Store) tx(ctx context.Context, what string) (*gen.Queries, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return nil, errors.New("datasets/postgres: " + what + " outside InTx")
	}
	return s.q(ctx), nil
}

// InTx implements datasets.Store: fn runs in a transaction carried by its
// ctx, or in a savepoint of the caller's.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, datasets.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// Emit implements datasets.Store.
func (s *Store) Emit(ctx context.Context, e datasets.Event) error {
	if _, err := s.tx(ctx, "Emit"); err != nil {
		return err
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := s.events.Write(ctx, outbox.Live(e.Topic(), e.Type(), payload)); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// LockHolds implements datasets.Store.
func (s *Store) LockHolds(ctx context.Context) error {
	q, err := s.tx(ctx, "LockHolds")
	if err != nil {
		return err
	}
	return q.LockHolds(ctx)
}

// Insert implements datasets.Store.
func (s *Store) Insert(ctx context.Context, d datasets.DataSet, limit int) error {
	q, err := s.tx(ctx, "Insert")
	if err != nil {
		return err
	}
	if err := q.LockChannel(ctx, d.ChannelID); err != nil {
		return err
	}
	columns, source, err := jsonOf(d)
	if err != nil {
		return err
	}
	n, err := q.InsertDataSet(ctx, gen.InsertDataSetParams{
		ID: d.ID, ChannelID: d.ChannelID, Name: d.Name, Columns: columns, KeyColumn: textPtr(d.Key), Audience: string(d.Audience),
		People: list(d.People), Groups: list(d.Groups), Source: source, CreatedBy: idPtr(d.CreatedBy), CreatedAt: d.CreatedAt, DataSetLimit: int64(limit),
	})
	if err == nil && n == 0 {
		return fmt.Errorf("%w: the channel has %d data sets, the most it may have", datasets.ErrConflict, limit)
	}
	return err
}

// EmptyTwin implements datasets.Store.
func (s *Store) EmptyTwin(ctx context.Context, d datasets.DataSet) (datasets.DataSet, error) {
	q, err := s.tx(ctx, "EmptyTwin")
	if err != nil {
		return datasets.DataSet{}, err
	}
	if err := q.LockChannel(ctx, d.ChannelID); err != nil {
		return datasets.DataSet{}, err
	}
	columns, _, err := jsonOf(d)
	if err != nil {
		return datasets.DataSet{}, err
	}
	r, err := q.EmptyTwin(ctx, gen.EmptyTwinParams{
		ChannelID: d.ChannelID, CreatedBy: d.CreatedBy, Name: d.Name, Columns: columns, KeyColumn: textPtr(d.Key), Audience: string(d.Audience),
	})
	if err != nil {
		return datasets.DataSet{}, mapErr(err)
	}
	return dataSetOf(r)
}

// DataSet implements datasets.Store.
func (s *Store) DataSet(ctx context.Context, id uuid.UUID) (datasets.DataSet, error) {
	r, err := s.q(ctx).DataSet(ctx, id)
	if err != nil {
		return datasets.DataSet{}, mapErr(err)
	}
	return dataSetOf(r)
}

// Lock implements datasets.Store.
func (s *Store) Lock(ctx context.Context, id uuid.UUID) (datasets.DataSet, error) {
	q, err := s.tx(ctx, "Lock")
	if err != nil {
		return datasets.DataSet{}, err
	}
	r, err := q.LockDataSet(ctx, id)
	if err != nil {
		return datasets.DataSet{}, mapErr(err)
	}
	return dataSetOf(r)
}

// Of implements datasets.Store.
func (s *Store) Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]datasets.DataSet, error) {
	rows, err := s.q(ctx).DataSetsOf(ctx, gen.DataSetsOfParams{ChannelID: channelID, Before: idPtr(before), RowLimit: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	return each(rows, dataSetOf)
}

// Update implements datasets.Store.
func (s *Store) Update(ctx context.Context, d datasets.DataSet) error {
	q, err := s.tx(ctx, "Update")
	if err != nil {
		return err
	}
	columns, source, err := jsonOf(d)
	if err != nil {
		return err
	}
	return q.UpdateDataSet(ctx, gen.UpdateDataSetParams{
		ID: d.ID, Name: d.Name, Columns: columns, KeyColumn: textPtr(d.Key), Audience: string(d.Audience), People: list(d.People), Groups: list(d.Groups),
		Source: source, Version: safecast.IntToInt32(d.Version), UpdatedAt: d.UpdatedAt, WidenedAt: timePtr(d.WidenedAt),
	})
}

// Delete implements datasets.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteDataSet(ctx, id)
}

// MarkWritten implements datasets.Store.
func (s *Store) MarkWritten(ctx context.Context, d datasets.DataSet) error {
	return s.q(ctx).MarkWritten(ctx, gen.MarkWrittenParams{
		ID: d.ID, WrittenAt: timePtr(d.WrittenAt), Minute: timePtr(d.Minute), Writes: safecast.IntToInt32(d.Writes),
	})
}

// MarkFailed implements datasets.Store.
func (s *Store) MarkFailed(ctx context.Context, id uuid.UUID, f datasets.Failure) error {
	return s.q(ctx).MarkFailed(ctx, gen.MarkFailedParams{ID: id, FailedAt: timePtr(f.At), Failure: textPtr(string(f.Reason))})
}

// ClearWritten implements datasets.Store.
func (s *Store) ClearWritten(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).ClearWritten(ctx, id)
}

// Agree implements datasets.Store.
func (s *Store) Agree(ctx context.Context, id, person uuid.UUID, source string, at time.Time) error {
	return s.q(ctx).Agree(ctx, gen.AgreeParams{DataSetID: id, Person: person, Source: source, AgreedAt: at})
}

// Agreement implements datasets.Store.
func (s *Store) Agreement(ctx context.Context, id, person uuid.UUID) (string, error) {
	rows, err := s.q(ctx).Agreement(ctx, gen.AgreementParams{DataSetID: id, Person: person})
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0], nil
}

// Policy implements datasets.Store.
func (s *Store) Policy(ctx context.Context) (datasets.Policy, error) {
	rows, err := s.q(ctx).Policy(ctx)
	if err != nil || len(rows) == 0 {
		return datasets.DefaultPolicy(), err
	}
	r := rows[0]
	return datasets.Policy{
		Version: int(r.Version), Limits: datasets.Limits{PerChannel: int(r.PerChannel), Rows: int(r.Rows), WritesPerMinute: int(r.WritesPerMinute)},
		Tools: r.Tools, UpdatedBy: idOf(r.UpdatedBy), UpdatedAt: r.UpdatedAt,
	}, nil
}

// SetPolicy implements datasets.Store.
func (s *Store) SetPolicy(ctx context.Context, p datasets.Policy, from int) error {
	in := gen.InsertPolicyParams{
		Version: safecast.IntToInt32(p.Version), PerChannel: safecast.IntToInt32(p.Limits.PerChannel), Rows: safecast.IntToInt32(p.Limits.Rows),
		WritesPerMinute: safecast.IntToInt32(p.Limits.WritesPerMinute), Tools: p.Tools, UpdatedBy: idPtr(p.UpdatedBy), UpdatedAt: p.UpdatedAt,
	}
	var n int64
	var err error
	if from == 0 {
		n, err = s.q(ctx).InsertPolicy(ctx, in)
	} else {
		n, err = s.q(ctx).UpdatePolicy(ctx, gen.UpdatePolicyParams{
			Version: in.Version, PerChannel: in.PerChannel, Rows: in.Rows, WritesPerMinute: in.WritesPerMinute, Tools: in.Tools,
			UpdatedBy: in.UpdatedBy, UpdatedAt: in.UpdatedAt, FromVersion: safecast.IntToInt32(from),
		})
	}
	if err == nil && n == 0 {
		return datasets.ErrStale
	}
	return err
}

func jsonOf(d datasets.DataSet) (columns, source []byte, err error) {
	if columns, err = json.Marshal(d.Columns); err != nil {
		return nil, nil, fmt.Errorf("encode columns: %w", err)
	}
	if d.Source == nil {
		return columns, nil, nil
	}
	source, err = json.Marshal(d.Source, json.Deterministic(true))
	return columns, source, err
}

func dataSetOf(r gen.DatasetsDataSet) (datasets.DataSet, error) {
	d := datasets.DataSet{
		ID: r.ID, ChannelID: r.ChannelID, Name: r.Name, Key: textOf(r.KeyColumn),
		Audience: datasets.Audience(r.Audience), People: r.People, Groups: r.Groups,
		Version: int(r.Version), WrittenAt: timeOf(r.WrittenAt), WidenedAt: timeOf(r.WidenedAt),
		Failure: datasets.Failure{At: timeOf(r.FailedAt), Reason: datasets.Reason(textOf(r.Failure))}, Minute: timeOf(r.Minute), Writes: int(r.Writes),
		CreatedBy: idOf(r.CreatedBy), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if err := json.Unmarshal(r.Columns, &d.Columns); err != nil {
		return datasets.DataSet{}, fmt.Errorf("read columns of data set %s: %w", r.ID, err)
	}
	if len(r.Source) == 0 {
		return d, nil
	}
	d.Source = &datasets.Source{}
	if err := json.Unmarshal(r.Source, d.Source); err != nil {
		return datasets.DataSet{}, fmt.Errorf("read source of data set %s: %w", r.ID, err)
	}
	return d, nil
}

func each[R, T any](rows []R, of func(R) (T, error)) ([]T, error) {
	out := make([]T, len(rows))
	for i, r := range rows {
		var err error
		if out[i], err = of(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return datasets.ErrNotFound
	}
	return err
}

// list is ids as a parameter: nil would be NULL.
func list(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// The pointers and back map a zero value to NULL.
func idPtr(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func idOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}

func textPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the compliance module's data in its PostgreSQL
// schema "compliance", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("compliance/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements compliance.Store. Events go into rho-kit's outbox in
// the same transaction, so a rolled-back change sends nothing.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// Option changes a Store.
type Option func(*Store)

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer, opts ...Option) *Store {
	s := &Store{pool: pool, events: events}
	for _, o := range opts {
		o(s)
	}
	return s
}

// InTx implements compliance.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, compliance.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements compliance.Store.
func (s *Store) Emit(ctx context.Context, e compliance.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("compliance/postgres: Emit outside InTx")
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(e.Topic, string(e.Type), payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

var _ compliance.Store = (*Store)(nil)

// Policy implements compliance.Store.
func (s *Store) Policy(ctx context.Context) (compliance.Policy, error) {
	row, err := s.q(ctx).Policy(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return compliance.DefaultPolicy, nil
	}
	if err != nil {
		return compliance.Policy{}, err
	}
	return compliance.Policy{
		MessageDays: int(row.MessageDays), NotificationReadDays: int(row.NotificationReadDays), NotificationDays: int(row.NotificationDays),
	}, nil
}

// SavePolicy implements compliance.Store.
func (s *Store) SavePolicy(ctx context.Context, p compliance.Policy, at time.Time) error {
	return s.q(ctx).SavePolicy(ctx, gen.SavePolicyParams{
		MessageDays: days(p.MessageDays), NotificationReadDays: days(p.NotificationReadDays), NotificationDays: days(p.NotificationDays), UpdatedAt: at,
	})
}

// ChannelPolicies implements compliance.Store.
func (s *Store) ChannelPolicies(ctx context.Context) ([]compliance.ChannelPolicy, error) {
	rows, err := s.q(ctx).ChannelPolicies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]compliance.ChannelPolicy, len(rows))
	for i, r := range rows {
		out[i] = compliance.ChannelPolicy{ChannelID: r.ChannelID, MessageDays: int(r.MessageDays)}
	}
	return out, nil
}

// ChannelPolicy implements compliance.Store.
func (s *Store) ChannelPolicy(ctx context.Context, channelID uuid.UUID) (compliance.ChannelPolicy, error) {
	r, err := s.q(ctx).ChannelPolicy(ctx, channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return compliance.ChannelPolicy{}, compliance.ErrNotFound
	}
	return compliance.ChannelPolicy{ChannelID: r.ChannelID, MessageDays: int(r.MessageDays)}, err
}

// SaveChannelPolicy implements compliance.Store.
func (s *Store) SaveChannelPolicy(ctx context.Context, p compliance.ChannelPolicy, at time.Time) error {
	if p.MessageDays == 0 {
		return s.q(ctx).DeleteChannelPolicy(ctx, p.ChannelID)
	}
	return s.q(ctx).SaveChannelPolicy(ctx, gen.SaveChannelPolicyParams{ChannelID: p.ChannelID, MessageDays: days(p.MessageDays), UpdatedAt: at})
}

// AddErasure implements compliance.Store.
func (s *Store) AddErasure(ctx context.Context, e compliance.Erasure, at time.Time) error {
	kept := make(map[string]jsontext.Value, len(e.Kept))
	for part, raw := range e.Kept {
		kept[part] = raw
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return s.q(ctx).AddErasure(ctx, gen.AddErasureParams{UserID: e.UserID, RequestedAt: at, Kept: raw, Visitor: e.Visitor,
		RequestedBy: optional(e.RequestedBy), RequestedKey: optional(e.RequestedKey)})
}

// optional is id for a column that is NULL for none.
func optional(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

// PendingErasures implements compliance.Store.
func (s *Store) PendingErasures(ctx context.Context) ([]compliance.Erasure, error) {
	rows, err := s.q(ctx).PendingErasures(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]compliance.Erasure, len(rows))
	for i, r := range rows {
		var kept map[string]jsontext.Value
		if err := json.Unmarshal(r.Kept, &kept); err != nil {
			return nil, fmt.Errorf("the erasure of %s: %w", r.UserID, err)
		}
		out[i] = compliance.Erasure{UserID: r.UserID, Visitor: r.Visitor, RequestedAt: r.RequestedAt,
			RequestedBy: maybe.Value(r.RequestedBy), RequestedKey: maybe.Value(r.RequestedKey), Kept: map[string][]byte{}}
		for part, raw := range kept {
			out[i].Kept[part] = raw
		}
	}
	return out, nil
}

// MarkAudited implements compliance.Store.
func (s *Store) MarkAudited(ctx context.Context, userID uuid.UUID, at time.Time) (compliance.Erasure, bool, error) {
	audited, err := s.q(ctx).ErasureAudited(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return compliance.Erasure{}, false, compliance.ErrNotFound
	}
	if err != nil || audited {
		return compliance.Erasure{}, false, err
	}
	r, err := s.q(ctx).MarkErasureAudited(ctx, gen.MarkErasureAuditedParams{UserID: userID, AuditedAt: &at})
	if err != nil {
		return compliance.Erasure{}, false, err
	}
	return compliance.Erasure{UserID: userID, RequestedAt: r.RequestedAt,
		RequestedBy: maybe.Value(r.RequestedBy), RequestedKey: maybe.Value(r.RequestedKey)}, true, nil
}

// DropErasure implements compliance.Store.
func (s *Store) DropErasure(ctx context.Context, userID uuid.UUID, requestedAt time.Time) (bool, error) {
	n, err := s.q(ctx).DropErasure(ctx, gen.DropErasureParams{UserID: userID, RequestedAt: requestedAt})
	return n > 0, err
}

// FinishErasure implements compliance.Store.
func (s *Store) FinishErasure(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).FinishErasure(ctx, userID)
}

// days stores a period the service checked against its bounds.
func days(n int) int32 { return safecast.IntToInt32(min(max(n, 0), compliance.MaxMessageDays)) }

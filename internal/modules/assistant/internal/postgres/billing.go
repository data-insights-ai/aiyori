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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Billing implements billing.Store on the schema assistant.
type Billing struct {
	changes changes
}

// NewBilling returns the billing store on a pool or a connection: a
// key's change and its event are one transaction.
func NewBilling(db *pgxbackend.Pool, opts ...Option,
) *Billing {
	return &Billing{changes: newChanges(db, opts)}
}

// Policy implements billing.Store.
func (b *Billing) Policy(ctx context.Context) (billing.Policy, error) {
	p, err := b.q(ctx).Policy(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.PolicyOrganization, nil
	}
	return billing.Policy(p), err
}

// SetPolicy implements billing.Store.
func (b *Billing) SetPolicy(ctx context.Context, p billing.Policy, by uuid.UUID, at time.Time, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return q.SetPolicy(ctx, gen.SetPolicyParams{Policy: string(p), UpdatedBy: by, UpdatedAt: at})
	})
}

// InsertKey implements billing.Store.
func (b *Billing) InsertKey(ctx context.Context, k billing.Key, sealed []byte, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		err := q.InsertKey(ctx, gen.InsertKeyParams{
			ID: k.ID, Scope: string(k.Scope), OwnerID: ownerOf(k), Provider: k.Provider, Sealed: sealed, Last4: k.Last4,
			MonthlyLimitMicros: micros(k.MonthlyLimit), PersonLimitMicros: micros(k.PersonLimit),
			CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
		})
		if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
			return fmt.Errorf("%w: provider: its owner has a key of this provider", assistant.ErrConflict)
		}
		return err
	})
}

// Key implements billing.Store.
func (b *Billing) Key(ctx context.Context, id uuid.UUID) (billing.Key, error) {
	row, err := b.q(ctx).Key(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Key{}, assistant.ErrNotFound
	}
	return toKey(row), err
}

// Keys implements billing.Store.
func (b *Billing) Keys(ctx context.Context, scope runs.KeyScope, owners []uuid.UUID) ([]billing.Key, error) {
	var rows []gen.KeyRow
	if owners == nil {
		all, err := b.q(ctx).KeysOfScope(ctx, string(scope))
		if err != nil {
			return nil, err
		}
		for _, r := range all {
			rows = append(rows, gen.KeyRow(r))
		}
	} else {
		some, err := b.q(ctx).KeysOfOwners(ctx, gen.KeysOfOwnersParams{Scope: string(scope), Owners: owners})
		if err != nil {
			return nil, err
		}
		for _, r := range some {
			rows = append(rows, gen.KeyRow(r))
		}
	}
	out := make([]billing.Key, len(rows))
	for i, r := range rows {
		out[i] = toKey(r)
	}
	return out, nil
}

// Sealed implements billing.Store.
func (b *Billing) Sealed(ctx context.Context, id uuid.UUID) ([]byte, error) {
	sealed, err := b.q(ctx).Sealed(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, assistant.ErrNotFound
	}
	return sealed, err
}

// ReplaceSecret implements billing.Store.
func (b *Billing) ReplaceSecret(ctx context.Context, id uuid.UUID, sealed []byte, last4 string, at time.Time, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return found(q.ReplaceSecret(ctx, gen.ReplaceSecretParams{ID: id, Sealed: sealed, Last4: last4, UpdatedAt: at}))
	})
}

// SetLimits implements billing.Store.
func (b *Billing) SetLimits(ctx context.Context, id uuid.UUID, monthly, person *billing.Micros, at time.Time, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return found(q.SetLimits(ctx, gen.SetLimitsParams{
			ID: id, MonthlyLimitMicros: micros(monthly), PersonLimitMicros: micros(person), UpdatedAt: at,
		}))
	})
}

// DeleteKey implements billing.Store.
func (b *Billing) DeleteKey(ctx context.Context, id uuid.UUID, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error { return found(q.DeleteKey(ctx, id)) })
}

// PersonLimits implements billing.Store.
func (b *Billing) PersonLimits(ctx context.Context) ([]billing.PersonLimit, error) {
	rows, err := b.q(ctx).PersonLimits(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]billing.PersonLimit, len(rows))
	for i, r := range rows {
		out[i] = billing.PersonLimit{UserID: r.UserID, MonthlyLimit: billing.Micros(r.MonthlyLimitMicros), UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}

// PersonLimit implements billing.Store.
func (b *Billing) PersonLimit(ctx context.Context, userID uuid.UUID) (*billing.Micros, error) {
	n, err := b.q(ctx).PersonLimit(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return new(billing.Micros(n)), nil
}

// SetPersonLimit implements billing.Store.
func (b *Billing) SetPersonLimit(ctx context.Context, l billing.PersonLimit, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return q.SetPersonLimit(ctx, gen.SetPersonLimitParams{
			UserID: l.UserID, MonthlyLimitMicros: int64(l.MonthlyLimit), UpdatedBy: l.UpdatedBy, UpdatedAt: l.UpdatedAt,
		})
	})
}

// DeletePersonLimit implements billing.Store.
func (b *Billing) DeletePersonLimit(ctx context.Context, userID uuid.UUID, ch assistant.Event) error {
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return found(q.DeletePersonLimit(ctx, userID))
	})
}

// Spent implements billing.Store.
func (b *Billing) Spent(ctx context.Context, key uuid.UUID, person *uuid.UUID, from, to time.Time) (billing.Micros, error) {
	n, err := b.q(ctx).Spent(ctx, gen.SpentParams{KeyID: nullable(key), FromTime: from, ToTime: to, Person: person})
	return billing.Micros(n), err
}

// Usage implements billing.Store.
func (b *Billing) Usage(ctx context.Context, q billing.UsageQuery) ([]billing.UsageRow, error) {
	var rows []gen.UsageByModelRow
	switch q.By {
	case billing.ByPerson:
		got, err := b.q(ctx).UsageByPerson(ctx, gen.UsageByPersonParams{StartedAt: q.From, StartedAt_2: q.To, Person: q.PersonID})
		if err != nil {
			return nil, err
		}
		for _, r := range got {
			rows = append(rows, gen.UsageByModelRow(r))
		}
	case billing.ByChannel:
		got, err := b.q(ctx).UsageByChannel(ctx, gen.UsageByChannelParams{StartedAt: q.From, StartedAt_2: q.To, Person: q.PersonID})
		if err != nil {
			return nil, err
		}
		for _, r := range got {
			rows = append(rows, gen.UsageByModelRow(r))
		}
	default:
		got, err := b.q(ctx).UsageByModel(ctx, gen.UsageByModelParams{StartedAt: q.From, StartedAt_2: q.To, Person: q.PersonID})
		if err != nil {
			return nil, err
		}
		rows = got
	}
	out := make([]billing.UsageRow, len(rows))
	for i, r := range rows {
		out[i] = billing.UsageRow{
			Group: r.Grp, Provider: r.Provider, Runs: int(r.Runs), InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, Cost: billing.Micros(r.Cost),
		}
	}
	return out, nil
}

func toKey(r gen.KeyRow) billing.Key {
	k := billing.Key{
		ID: r.ID, Scope: runs.KeyScope(r.Scope), Provider: r.Provider, Last4: r.Last4,
		MonthlyLimit: fromMicros(r.MonthlyLimitMicros), PersonLimit: fromMicros(r.PersonLimitMicros),
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.OwnerID != nil {
		k.OwnerID = *r.OwnerID
	}
	return k
}

func ownerOf(k billing.Key) *uuid.UUID {
	if k.Scope == runs.ScopeOrganization {
		return nil
	}
	return &k.OwnerID
}

func micros(m *billing.Micros) pgtype.Int8 {
	if m == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: int64(*m), Valid: true}
}

func fromMicros(n pgtype.Int8) *billing.Micros {
	if !n.Valid {
		return nil
	}
	return new(billing.Micros(n.Int64))
}

func found(rows int64, err error) error {
	if err == nil && rows == 0 {
		return assistant.ErrNotFound
	}
	return err
}

// SearchModel implements billing.Store.
func (b *Billing) SearchModel(ctx context.Context) (embeddings.SearchModel, error) {
	row, err := b.q(ctx).SearchModel(ctx)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (row.Provider == nil || row.Model == nil) {
		return embeddings.SearchModel{}, nil
	}
	if err != nil {
		return embeddings.SearchModel{}, err
	}
	return embeddings.SearchModel{Provider: *row.Provider, Model: *row.Model}, nil
}

// SetSearchModel implements billing.Store; the zero model turns the
// search off.
func (b *Billing) SetSearchModel(ctx context.Context, m embeddings.SearchModel, by uuid.UUID, at time.Time, ch assistant.Event) error {
	p := gen.SetSearchModelParams{UpdatedBy: by, UpdatedAt: at}
	if m.On() {
		p.Provider, p.Model = &m.Provider, &m.Model
	}
	return b.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		return q.SetSearchModel(ctx, p)
	})
}

// BusiestRequesters implements billing.Store.
func (b *Billing) BusiestRequesters(ctx context.Context, since time.Time, n int) ([]billing.Requested, error) {
	rows, err := b.q(ctx).BusiestRequesters(ctx, gen.BusiestRequestersParams{Since: since, Max: safecast.IntToInt32(n)})
	out := make([]billing.Requested, len(rows))
	for i, r := range rows {
		out[i] = billing.Requested{PersonID: r.ID, Runs: int(r.Used)}
	}
	return out, err
}

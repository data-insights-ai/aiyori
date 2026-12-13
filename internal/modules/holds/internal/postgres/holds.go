// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Store implements holds.Store.
type Store struct{ base }

var _ holds.Store = (*Store)(nil)

// NewStore returns the holds on pool, whose events go through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{newBase(pool, events, nil)}
}

// InTx implements holds.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, holds.Store) error) error {
	return s.inTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// LockHolds implements holds.Store.
func (s *Store) LockHolds(ctx context.Context) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("holds/postgres: LockHolds outside InTx")
	}
	return s.q(ctx).LockHoldsExclusive(ctx)
}

// InsertHold implements holds.Store; in InTx.
func (s *Store) InsertHold(ctx context.Context, h holds.Hold) error {
	err := s.q(ctx).InsertHold(ctx, gen.InsertHoldParams{ID: h.ID, Matter: h.Matter, Description: h.Description, FromAt: timePtr(h.From), ToAt: timePtr(h.To),
		CreatedBy: idPtr(h.CreatedBy), CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt})
	if err != nil {
		return err
	}
	return s.named(ctx, h)
}

// named writes what h names, replacing what it named.
func (s *Store) named(ctx context.Context, h holds.Hold) error {
	if err := s.q(ctx).DeleteCustodians(ctx, h.ID); err != nil {
		return err
	}
	if err := s.q(ctx).DeleteChannels(ctx, h.ID); err != nil {
		return err
	}
	for _, c := range h.Custodians {
		if err := s.q(ctx).InsertCustodian(ctx, gen.InsertCustodianParams{HoldID: h.ID, PersonID: c.PersonID, Name: c.Name, Email: c.Email}); err != nil {
			return err
		}
	}
	for _, id := range h.Channels {
		if err := s.q(ctx).InsertChannel(ctx, gen.InsertChannelParams{HoldID: h.ID, ChannelID: id}); err != nil {
			return err
		}
	}
	return nil
}

// UpdateHold implements holds.Store; in InTx.
func (s *Store) UpdateHold(ctx context.Context, h holds.Hold, read int) (bool, error) {
	n, err := s.q(ctx).UpdateHold(ctx, gen.UpdateHoldParams{ID: h.ID, Matter: h.Matter, Description: h.Description, FromAt: timePtr(h.From), ToAt: timePtr(h.To),
		UpdatedAt: h.UpdatedAt, ReadVersion: safecast.IntToInt32(read)})
	if err != nil || n == 0 {
		return false, err
	}
	return true, s.named(ctx, h)
}

// ReleaseHold implements holds.Store; in InTx.
func (s *Store) ReleaseHold(ctx context.Context, id, by uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).ReleaseHold(ctx, gen.ReleaseHoldParams{ID: id, ReleasedBy: idPtr(by), ReleasedAt: &at})
	return n == 1, err
}

// Hold implements holds.Store.
func (s *Store) Hold(ctx context.Context, id uuid.UUID) (holds.Hold, error) {
	return s.hold(ctx, id, false)
}

// Holds implements holds.Store.
func (s *Store) Holds(ctx context.Context, before uuid.UUID, limit int) ([]holds.Hold, error) {
	rows, err := s.q(ctx).Holds(ctx, gen.HoldsParams{Before: before, RowLimit: safecast.IntToInt32(min(limit, 200))})
	if err != nil {
		return nil, err
	}
	return s.complete(ctx, rows)
}

// ActiveHolds implements holds.Store.
func (s *Store) ActiveHolds(ctx context.Context) ([]holds.Hold, error) {
	rows, err := s.q(ctx).ActiveHolds(ctx)
	if err != nil {
		return nil, err
	}
	return s.complete(ctx, rows)
}

// HoldsOfCustodian implements holds.Store.
func (s *Store) HoldsOfCustodian(ctx context.Context, person uuid.UUID) ([]holds.Hold, error) {
	rows, err := s.q(ctx).HoldsOfCustodian(ctx, person)
	if err != nil {
		return nil, err
	}
	return s.complete(ctx, rows)
}

// EraseCustodian implements holds.Store.
func (s *Store) EraseCustodian(ctx context.Context, person uuid.UUID) error {
	return s.q(ctx).EraseCustodian(ctx, person)
}

// ForgetActor implements holds.Store.
func (s *Store) ForgetActor(ctx context.Context, person uuid.UUID) error {
	if err := s.q(ctx).ForgetActor(ctx, &person); err != nil {
		return err
	}
	if err := s.q(ctx).ForgetSettingsActor(ctx, &person); err != nil {
		return err
	}
	return s.q(ctx).ForgetStepActor(ctx, &person)
}

// Settings implements holds.Store: the defaults before anyone set them.
func (s *Store) Settings(ctx context.Context) (holds.Settings, error) {
	row, err := s.q(ctx).Settings(ctx)
	if errors.Is(mapErr(err), holds.ErrNotFound) {
		return holds.Settings{}, nil
	}
	if err != nil {
		return holds.Settings{}, err
	}
	return holds.Settings{EncryptedChannelsForbidden: row.EncryptedChannelsForbidden, UpdatedBy: maybe.Value(row.UpdatedBy), UpdatedAt: row.UpdatedAt}, nil
}

// SaveSettings implements holds.Store.
func (s *Store) SaveSettings(ctx context.Context, set holds.Settings) error {
	return s.q(ctx).SaveSettings(ctx, gen.SaveSettingsParams{
		EncryptedChannelsForbidden: set.EncryptedChannelsForbidden, UpdatedBy: idPtr(set.UpdatedBy), UpdatedAt: set.UpdatedAt,
	})
}

// Changed implements holds.Store.
func (s *Store) Changed(ctx context.Context, holdID uuid.UUID, to []uuid.UUID) error {
	return s.changed(ctx, holdID, to)
}

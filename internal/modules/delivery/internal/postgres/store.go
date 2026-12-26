// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the delivery module's data in its PostgreSQL
// schema "delivery", through the queries sqlc generates into gen. Events
// go into rho-kit's outbox in the transaction of their change.
package postgres

import (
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
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify"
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
		panic("delivery/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements delivery.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

var _ delivery.Store = (*Store)(nil)

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

// InTx implements delivery.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, delivery.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements delivery.Store, as notify writes its events.
func (s *Store) Emit(ctx context.Context, e notify.Event) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("delivery/postgres: Emit outside InTx")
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

func toChoice(r gen.DeliveryChoice) delivery.Choice {
	c := delivery.Choice{
		UserID: r.UserID, Push: r.Push, DigestHour: -1, AddressHash: r.DigestAddressHash,
		TokenHash: r.DigestTokenHash, TokenAddress: r.DigestTokenAddress,
	}
	if r.DigestHour.Valid {
		c.DigestHour = int(r.DigestHour.Int16)
	}
	if r.DigestTokenSentAt != nil {
		c.TokenSentAt = *r.DigestTokenSentAt
	}
	if r.DigestSentOn.Valid {
		c.SentOn = r.DigestSentOn.Time
	}
	if r.MissedMinutes.Valid {
		c.MissedEvery = time.Duration(r.MissedMinutes.Int16) * time.Minute
	}
	if r.MissedSentAt != nil {
		c.MissedUntil = *r.MissedSentAt
	}
	c.PushDelay = time.Duration(r.PushDelaySeconds) * time.Second
	if r.MailRefusedAt != nil {
		c.RefusedAt, c.RefusedAddress = *r.MailRefusedAt, r.MailRefusedAddress
	}
	return c
}

func date(t time.Time) pgtype.Date {
	return pgtype.Date{Time: t, Valid: !t.IsZero()}
}

// ChoiceOf implements delivery.Store.
func (s *Store) ChoiceOf(ctx context.Context, userID uuid.UUID) (delivery.Choice, error) {
	r, err := s.q(ctx).ChoiceOf(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return delivery.DefaultChoice(userID), nil
	}
	return toChoice(r), err
}

// ChoicesOf implements delivery.Store.
func (s *Store) ChoicesOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]delivery.Choice, error) {
	rows, err := s.q(ctx).ChoicesOf(ctx, ids)
	out := make(map[uuid.UUID]delivery.Choice, len(rows))
	for _, r := range rows {
		out[r.UserID] = toChoice(r)
	}
	return out, err
}

// LockChoice implements delivery.Store, in a transaction only: it adds
// the default row when the person has none, then holds it until the
// transaction ends.
func (s *Store) LockChoice(ctx context.Context, userID uuid.UUID, at time.Time) (delivery.Choice, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return delivery.Choice{}, errors.New("delivery/postgres: LockChoice outside InTx")
	}
	if err := s.q(ctx).AddDefaultChoice(ctx, gen.AddDefaultChoiceParams{UserID: userID, UpdatedAt: at}); err != nil {
		return delivery.Choice{}, err
	}
	r, err := s.q(ctx).ChoiceForUpdate(ctx, userID)
	return toChoice(r), err
}

// SaveChoice implements delivery.Store.
func (s *Store) SaveChoice(ctx context.Context, d delivery.Choice, at time.Time) error {
	p := gen.SaveChoiceParams{
		UserID: d.UserID, Push: d.Push, DigestAddressHash: d.AddressHash, DigestTokenHash: d.TokenHash,
		DigestTokenAddress: d.TokenAddress, DigestSentOn: date(d.SentOn), UpdatedAt: at,
		PushDelaySeconds: safecast.Int64ToInt16(int64(d.PushDelay / time.Second)),
	}
	if d.DigestHour >= 0 {
		p.DigestHour = pgtype.Int2{Int16: safecast.IntToInt16(d.DigestHour), Valid: true}
	}
	if d.MissedEvery > 0 {
		p.MissedMinutes = pgtype.Int2{Int16: safecast.Int64ToInt16(int64(d.MissedEvery / time.Minute)), Valid: true}
	}
	if !d.TokenSentAt.IsZero() {
		p.DigestTokenSentAt = &d.TokenSentAt
	}
	if !d.RefusedAt.IsZero() {
		p.MailRefusedAt, p.MailRefusedAddress = &d.RefusedAt, d.RefusedAddress
	}
	return s.q(ctx).SaveChoice(ctx, p)
}

// DigestsOn implements delivery.Store.
func (s *Store) DigestsOn(ctx context.Context) ([]delivery.Choice, error) {
	rows, err := s.q(ctx).DigestsOn(ctx)
	out := make([]delivery.Choice, len(rows))
	for i, r := range rows {
		out[i] = toChoice(r)
	}
	return out, err
}

// ClaimDigest implements delivery.Store.
func (s *Store) ClaimDigest(ctx context.Context, userID uuid.UUID, day time.Time) (bool, error) {
	rows, err := s.q(ctx).ClaimDigest(ctx, gen.ClaimDigestParams{UserID: userID, Day: date(day)})
	return rows == 1, err
}

// ClaimMissed implements delivery.Store.
func (s *Store) ClaimMissed(ctx context.Context, userID uuid.UUID, until time.Time) (bool, error) {
	rows, err := s.q(ctx).ClaimMissed(ctx, gen.ClaimMissedParams{UserID: userID, Until: until})
	return rows == 1, err
}

// RestartMissed implements delivery.Store.
func (s *Store) RestartMissed(ctx context.Context, userIDs []uuid.UUID, at time.Time) error {
	return s.q(ctx).RestartMissed(ctx, gen.RestartMissedParams{UserIds: userIDs, Until: at})
}

// ReleaseMissed implements delivery.Store.
func (s *Store) ReleaseMissed(ctx context.Context, userID uuid.UUID, until, previous time.Time) error {
	var before *time.Time
	if !previous.IsZero() {
		before = &previous
	}
	return s.q(ctx).ReleaseMissed(ctx, gen.ReleaseMissedParams{UserID: userID, Until: until, Previous: before})
}

// ReleaseDigest implements delivery.Store.
func (s *Store) ReleaseDigest(ctx context.Context, userID uuid.UUID, day, previous time.Time) error {
	return s.q(ctx).ReleaseDigest(ctx, gen.ReleaseDigestParams{UserID: userID, Day: date(day), Previous: date(previous)})
}

func toSubscription(r gen.DeliveryPushSubscription) delivery.Subscription {
	return delivery.Subscription{
		ID: r.ID, UserID: r.UserID, Endpoint: r.Endpoint, P256dh: r.P256dh, Auth: r.Auth, CreatedAt: r.CreatedAt, RenewedAt: r.RenewedAt,
		Withdraws: r.WithdrawsAt != nil && r.WithdrawsAt.Equal(r.RenewedAt),
	}
}

// SavePushSubscription implements delivery.Store, in one transaction.
func (s *Store) SavePushSubscription(ctx context.Context, sub delivery.Subscription, keep int) (delivery.Subscription, error) {
	var saved gen.DeliveryPushSubscription
	save := func(q *gen.Queries) error {
		var err error
		saved, err = q.SavePushSubscription(ctx, gen.SavePushSubscriptionParams{
			ID: sub.ID, UserID: sub.UserID, Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, CreatedAt: sub.CreatedAt,
			Withdraws: sub.Withdraws,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return delivery.ErrConflict
		}
		if err != nil {
			return err
		}
		return q.TrimPushSubscriptions(ctx, gen.TrimPushSubscriptionsParams{UserID: sub.UserID, Keep: safecast.IntToInt32(keep)})
	}
	err := s.pool.InTx(ctx, func(ctx context.Context) error { return save(s.q(ctx)) })
	return toSubscription(saved), err
}

// PushSubscriptionsOf implements delivery.Store.
func (s *Store) PushSubscriptionsOf(ctx context.Context, userID uuid.UUID) ([]delivery.Subscription, error) {
	rows, err := s.q(ctx).PushSubscriptionsOf(ctx, userID)
	out := make([]delivery.Subscription, len(rows))
	for i, r := range rows {
		out[i] = toSubscription(r)
	}
	return out, err
}

// DeletePushSubscription implements delivery.Store.
func (s *Store) DeletePushSubscription(ctx context.Context, userID, id uuid.UUID) error {
	rows, err := s.q(ctx).DeletePushSubscription(ctx, gen.DeletePushSubscriptionParams{ID: id, UserID: userID})
	if err == nil && rows == 0 {
		return delivery.ErrNotFound
	}
	return err
}

// DeletePushEndpoint implements delivery.Store.
func (s *Store) DeletePushEndpoint(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeletePushEndpoint(ctx, id)
}

// PrunePushSubscriptions implements delivery.Store.
func (s *Store) PrunePushSubscriptions(ctx context.Context, renewedBefore time.Time, limit int) (int, error) {
	batch := gen.PrunePushSubscriptionsParams{RenewedBefore: renewedBefore, Batch: safecast.IntToInt32(limit)}
	rows, err := s.q(ctx).PrunePushSubscriptions(ctx, batch)
	return int(rows), err
}

// ClaimPush implements delivery.Store.
func (s *Store) ClaimPush(ctx context.Context, userID, about uuid.UUID, at time.Time) (bool, error) {
	rows, err := s.q(ctx).ClaimPush(ctx, gen.ClaimPushParams{UserID: userID, About: about, PushedAt: at})
	return rows == 1, err
}

// ReleasePush implements delivery.Store.
func (s *Store) ReleasePush(ctx context.Context, userID, about uuid.UUID) error {
	return s.q(ctx).ReleasePush(ctx, gen.ReleasePushParams{UserID: userID, About: about})
}

// PrunePushed implements delivery.Store.
func (s *Store) PrunePushed(ctx context.Context, before time.Time, limit int) (int, error) {
	rows, err := s.q(ctx).PrunePushed(ctx, gen.PrunePushedParams{Before: before, Batch: safecast.IntToInt32(limit)})
	return int(rows), err
}

// EraseUser implements delivery.Store, in one transaction.
func (s *Store) EraseUser(ctx context.Context, userID uuid.UUID) error {
	return s.InTx(ctx, func(ctx context.Context, tx delivery.Store) error {
		q := s.q(ctx)
		for _, del := range []func(context.Context, uuid.UUID) error{q.DeleteChoiceOf, q.DeletePushSubscriptionsOf, q.DeletePushedOf, q.DeleteAlertsOf} {
			if err := del(ctx, userID); err != nil {
				return err
			}
		}
		return nil
	})
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/postgres/gen"

	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/jackc/pgx/v5"
)

func toShare(r gen.SharesShare) shares.Share {
	return shares.Share{
		ID: r.ID, ChannelID: r.ChannelID, State: shares.ShareState(r.State), AccountID: maybe.Value(r.AccountID),
		CodeHash: r.CodeHash, ExpiresAt: r.ExpiresAt, SecretSalt: r.SecretSalt, SealedSecret: r.SealedSecret,
		PeerURL: maybe.Value(r.PeerUrl), PeerShareID: maybe.Value(r.PeerShareID), PeerName: maybe.Value(r.PeerName),
		PeerProtocolVersion: int(r.PeerProtocolVersion.Int32), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ConnectedAt: r.ConnectedAt,
	}
}

// InsertShare implements shares.Store.
func (s *Store) InsertShare(ctx context.Context, sh shares.Share) error {
	err := s.q(ctx).InsertShare(ctx, gen.InsertShareParams{
		ID: sh.ID, ChannelID: sh.ChannelID, State: string(sh.State), AccountID: ptr(sh.AccountID),
		CodeHash: sh.CodeHash, ExpiresAt: sh.ExpiresAt, SecretSalt: sh.SecretSalt, SealedSecret: sh.SealedSecret,
		PeerUrl: ptr(sh.PeerURL), PeerShareID: ptr(sh.PeerShareID), PeerName: ptr(sh.PeerName),
		PeerProtocolVersion: version(sh.PeerProtocolVersion), CreatedBy: sh.CreatedBy, CreatedAt: sh.CreatedAt, ConnectedAt: sh.ConnectedAt,
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: the channel is shared already", shares.ErrConflict)
	}
	return err
}

// ShareByID implements shares.Store.
func (s *Store) ShareByID(ctx context.Context, id uuid.UUID) (shares.Share, error) {
	r, err := s.q(ctx).ShareByID(ctx, id)
	return toShare(r), mapErr(err)
}

// ShareOfChannel implements shares.Store.
func (s *Store) ShareOfChannel(ctx context.Context, channelID uuid.UUID) (shares.Share, error) {
	r, err := s.q(ctx).ShareOfChannel(ctx, channelID)
	return toShare(r), mapErr(err)
}

// Shares implements shares.Store.
func (s *Store) Shares(ctx context.Context) ([]shares.Share, error) {
	rows, err := s.q(ctx).Shares(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]shares.Share, len(rows))
	for i, r := range rows {
		out[i] = toShare(r)
	}
	return out, nil
}

// ActivateShare implements shares.Store.
func (s *Store) ActivateShare(ctx context.Context, sh shares.Share) error {
	return one(s.q(ctx).ActivateShare(ctx, gen.ActivateShareParams{
		ID: sh.ID, AccountID: &sh.AccountID, PeerUrl: &sh.PeerURL, PeerShareID: &sh.PeerShareID, PeerName: &sh.PeerName, ConnectedAt: sh.ConnectedAt,
		PeerProtocolVersion: version(sh.PeerProtocolVersion),
	}))
}

// DeleteShare implements shares.Store; its deliveries go with it.
func (s *Store) DeleteShare(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).DeleteShare(ctx, id)
	return err
}

// QueueShareDelivery implements shares.Store.
func (s *Store) QueueShareDelivery(ctx context.Context, d shares.ShareDelivery) error {
	return s.q(ctx).QueueShareDelivery(ctx, gen.QueueShareDeliveryParams{
		ID: d.ID, ShareID: d.ShareID, Kind: string(d.Kind), SubjectID: d.SubjectID, NextAttemptAt: d.NextAttemptAt,
	})
}

// ClaimShareDelivery implements shares.Store.
func (s *Store) ClaimShareDelivery(ctx context.Context, now, leaseUntil time.Time) (shares.ShareDelivery, bool, error) {
	r, err := s.q(ctx).ClaimShareDelivery(ctx, gen.ClaimShareDeliveryParams{Now: &now, LeaseUntil: &leaseUntil, Waiting: &shares.WaitingForUpdate})
	if errors.Is(err, pgx.ErrNoRows) {
		return shares.ShareDelivery{}, false, nil
	}
	if err != nil {
		return shares.ShareDelivery{}, false, err
	}
	attempt := egress.Attempt{
		Status: egress.DeliveryStatus(r.Status), Attempts: int(r.Attempts), StatusCode: int(r.StatusCode.Int32),
		Error: maybe.Value(r.Error), NextAttemptAt: r.NextAttemptAt,
	}
	return shares.ShareDelivery{Attempt: attempt,
		ID: r.ID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ShareID: r.ShareID, Kind: shares.ShareDeliveryKind(r.Kind), SubjectID: r.SubjectID,
	}, true, nil
}

// FinishShareDelivery implements shares.Store; a delivery whose
// share ended meanwhile is gone, which is no error.
func (s *Store) FinishShareDelivery(ctx context.Context, d shares.ShareDelivery, lease time.Time) error {
	n, err := s.q(ctx).FinishShareDelivery(ctx, gen.FinishShareDeliveryParams{
		ID: d.ID, Status: string(d.Status), Attempts: safecast.IntToInt32(d.Attempts), StatusCode: statusCode(d.StatusCode),
		Error: ptr(d.Error), NextAttemptAt: d.NextAttemptAt, UpdatedAt: d.UpdatedAt, Lease: &lease,
	})
	return leased(ctx, n, err, d.ID, s.q(ctx).ShareDeliveryExists)
}

// ShareDeliveryCounts implements shares.Store.
func (s *Store) ShareDeliveryCounts(ctx context.Context, shareID uuid.UUID) (failed, waiting int, err error) {
	r, err := s.q(ctx).ShareDeliveryCounts(ctx, gen.ShareDeliveryCountsParams{ShareID: shareID, Waiting: &shares.WaitingForUpdate})
	return int(r.Failed), int(r.Waiting), err
}

// RaisePeerProtocolVersion implements shares.Store.
func (s *Store) RaisePeerProtocolVersion(ctx context.Context, shareID uuid.UUID, v int, now time.Time) error {
	return s.q(ctx).RaisePeerProtocolVersion(ctx, gen.RaisePeerProtocolVersionParams{
		ShareID: shareID, Version: version(v), Now: &now, Waiting: &shares.WaitingForUpdate,
	})
}

// ShareMessageSent implements shares.Store.
func (s *Store) ShareMessageSent(ctx context.Context, shareID, messageID uuid.UUID) (bool, error) {
	return s.q(ctx).ShareMessageSent(ctx, gen.ShareMessageSentParams{ShareID: shareID, SubjectID: messageID})
}

// DeleteShareDeliveriesBefore implements shares.Store.
func (s *Store) DeleteShareDeliveriesBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.q(ctx).DeleteShareDeliveriesBefore(ctx, t)
}

// ReceiveShareEvent implements shares.Store.
func (s *Store) ReceiveShareEvent(ctx context.Context, shareID, eventID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).InsertShareReceipt(ctx, gen.InsertShareReceiptParams{ShareID: shareID, EventID: eventID, ReceivedAt: at})
	return n == 1, err
}

// DeleteShareReceiptsBefore implements shares.Store.
func (s *Store) DeleteShareReceiptsBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.q(ctx).DeleteShareReceiptsBefore(ctx, t)
}

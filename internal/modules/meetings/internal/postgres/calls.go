// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres/gen"
)

// CallSettings implements meetings.Store.
func (s *Store) CallSettings(ctx context.Context, tool meetings.Tool) (meetings.CallSettings, error) {
	r, err := s.q(ctx).CallSettings(ctx, string(tool))
	if err != nil {
		return meetings.CallSettings{}, mapErr(err)
	}
	return meetings.CallSettings{
		Tool:      meetings.Tool(r.Tool),
		Push:      meetings.Push{Topic: maybe.Value(r.PubsubTopic), Account: maybe.Value(r.PushAccount)},
		AccountID: maybe.Value(r.AccountID), UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}, nil
}

// PutCallSettings implements meetings.Store.
func (s *Store) PutCallSettings(ctx context.Context, c meetings.CallSettings) error {
	return mapErr(s.q(ctx).PutCallSettings(ctx, gen.PutCallSettingsParams{
		Tool: string(c.Tool), PubsubTopic: ptr(c.Push.Topic), PushAccount: ptr(c.Push.Account), UpdatedBy: c.UpdatedBy, UpdatedAt: c.UpdatedAt,
	}))
}

// SetCallAccount implements meetings.Store.
func (s *Store) SetCallAccount(ctx context.Context, tool meetings.Tool, accountID uuid.UUID) (uuid.UUID, error) {
	id, err := s.q(ctx).SetCallAccount(ctx, gen.SetCallAccountParams{Tool: string(tool), AccountID: &accountID})
	if err != nil {
		return uuid.UUID{}, mapErr(err)
	}
	return maybe.Value(id), nil
}

// DeleteCallSettings implements meetings.Store.
func (s *Store) DeleteCallSettings(ctx context.Context, tool meetings.Tool) error {
	return mapErr(s.q(ctx).DeleteCallSettings(ctx, string(tool)))
}

func toCall(r gen.MeetingsCall) meetings.FollowedCall {
	return meetings.FollowedCall{
		ID: r.ID, UserID: r.UserID, Tool: meetings.Tool(r.Tool), Account: r.Account, ChannelID: r.ChannelID, KeyID: maybe.Value(r.KeyID),
		Space: r.Space, Title: r.Title,
		Subscription: maybe.Value(r.Subscription), ExpiresAt: r.ExpiresAt, DueAt: r.DueAt, FollowUntil: r.FollowUntil, CreatedAt: r.CreatedAt,
	}
}

// InsertCall implements meetings.Store.
func (s *Store) InsertCall(ctx context.Context, c meetings.FollowedCall) (bool, error) {
	n, err := s.q(ctx).InsertCall(ctx, gen.InsertCallParams{
		ID: c.ID, UserID: c.UserID, Tool: string(c.Tool), ChannelID: c.ChannelID, KeyID: ptr(c.KeyID), Space: c.Space, Title: c.Title,
		DueAt: c.DueAt, FollowUntil: c.FollowUntil, CreatedAt: c.CreatedAt, Account: c.Account,
	})
	return n == 1, mapErr(err)
}

// CallBySpace implements meetings.Store.
func (s *Store) CallBySpace(ctx context.Context, tool meetings.Tool, space string) (meetings.FollowedCall, error) {
	r, err := s.q(ctx).CallBySpace(ctx, gen.CallBySpaceParams{Tool: string(tool), Space: space})
	if err != nil {
		return meetings.FollowedCall{}, mapErr(err)
	}
	return toCall(r), nil
}

// CallByID implements meetings.Store.
func (s *Store) CallByID(ctx context.Context, id uuid.UUID) (meetings.FollowedCall, error) {
	r, err := s.q(ctx).CallByID(ctx, id)
	if err != nil {
		return meetings.FollowedCall{}, mapErr(err)
	}
	return toCall(r), nil
}

// CallsDue implements meetings.Store.
func (s *Store) CallsDue(ctx context.Context, now time.Time, limit int) ([]meetings.FollowedCall, error) {
	rows, err := s.q(ctx).CallsDue(ctx, gen.CallsDueParams{DueAt: now, Limit: safecast.IntToInt32(min(limit, 1000))})
	return mapRows(rows, err, toCall)
}

// CallsOf implements meetings.Store.
func (s *Store) CallsOf(ctx context.Context, userID uuid.UUID) ([]meetings.FollowedCall, error) {
	rows, err := s.q(ctx).CallsOf(ctx, userID)
	return mapRows(rows, err, toCall)
}

// SetCallSubscription implements meetings.Store.
func (s *Store) SetCallSubscription(ctx context.Context, id uuid.UUID, sub meetings.Subscription, due time.Time) error {
	return mapErr(s.q(ctx).SetCallSubscription(ctx, gen.SetCallSubscriptionParams{ID: id, Subscription: &sub.Name, ExpiresAt: &sub.Expires, DueAt: due}))
}

// DelayCall implements meetings.Store.
func (s *Store) DelayCall(ctx context.Context, id uuid.UUID, due time.Time) error {
	return mapErr(s.q(ctx).DelayCall(ctx, gen.DelayCallParams{ID: id, DueAt: due}))
}

// DeleteCallsBefore implements meetings.Store.
func (s *Store) DeleteCallsBefore(ctx context.Context, t time.Time) (int64, error) {
	n, err := s.q(ctx).DeleteCallsBefore(ctx, t)
	return n, mapErr(err)
}

func toCallImport(r gen.MeetingsCallImport) meetings.CallImport {
	return meetings.CallImport{
		ID: r.ID, CallID: r.CallID, Transcript: r.Transcript, Status: meetings.ImportStatus(r.Status), Attempts: int(r.Attempts), Error: maybe.Value(r.Error),
		MessageID: maybe.Value(r.MessageID), NextAttemptAt: r.NextAttemptAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// InsertCallImport implements meetings.Store: the call's foreign key
// refuses an import of a call that went meanwhile.
func (s *Store) InsertCallImport(ctx context.Context, i meetings.CallImport) (bool, error) {
	n, err := s.q(ctx).InsertCallImport(ctx, gen.InsertCallImportParams{ID: i.ID, CallID: i.CallID, Transcript: i.Transcript, NextAttemptAt: i.NextAttemptAt})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23503" {
		return false, meetings.ErrNotFound
	}
	return n == 1, mapErr(err)
}

// ClaimDueCallImport implements meetings.Store.
func (s *Store) ClaimDueCallImport(ctx context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (meetings.CallImport, bool, error) {
	rows, err := s.q(ctx).ClaimDueCallImport(ctx, gen.ClaimDueCallImportParams{LeaseUntil: &leaseUntil, MessageID: &messageID, Now: &now})
	if err != nil || len(rows) == 0 {
		return meetings.CallImport{}, false, mapErr(err)
	}
	return toCallImport(rows[0]), true, nil
}

// FinishCallImport implements meetings.Store.
func (s *Store) FinishCallImport(ctx context.Context, i meetings.CallImport, lease time.Time) error {
	n, err := s.q(ctx).FinishCallImport(ctx, gen.FinishCallImportParams{
		ID: i.ID, Status: string(i.Status), Error: ptr(i.Error), NextAttemptAt: i.NextAttemptAt, UpdatedAt: i.UpdatedAt, Lease: &lease,
	})
	if err != nil || n == 1 {
		return mapErr(err)
	}
	if exists, err := s.q(ctx).CallImportExists(ctx, i.ID); err != nil || exists {
		return cmp.Or(err, batchworker.ErrLeaseLost)
	}
	return nil
}

// CallBySubscription implements meetings.Store.
func (s *Store) CallBySubscription(ctx context.Context, tool meetings.Tool, name string) (meetings.FollowedCall, error) {
	r, err := s.q(ctx).CallBySubscription(ctx, gen.CallBySubscriptionParams{Tool: string(tool), Subscription: &name})
	if err != nil {
		return meetings.FollowedCall{}, mapErr(err)
	}
	return toCall(r), nil
}

// DeleteCall implements meetings.Store.
func (s *Store) DeleteCall(ctx context.Context, id uuid.UUID) error {
	return mapErr(s.q(ctx).DeleteCall(ctx, id))
}

// DeleteCallsAt implements meetings.Store.
func (s *Store) DeleteCallsAt(ctx context.Context, tool meetings.Tool) error {
	return mapErr(s.q(ctx).DeleteCallsAt(ctx, string(tool)))
}

// DeleteCallsOf implements meetings.Store.
func (s *Store) DeleteCallsOf(ctx context.Context, userID uuid.UUID) error {
	return mapErr(s.q(ctx).DeleteCallsOf(ctx, userID))
}

// SystemAccountsAmong implements meetings.Store.
func (s *Store) SystemAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).SystemAccountsAmong(ctx, ids)
}

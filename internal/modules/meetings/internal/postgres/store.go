// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres/gen"
)

// PutApp implements meetings.Store.
func (s *Store) PutApp(ctx context.Context, a meetings.App) error {
	return s.q(ctx).PutApp(ctx, gen.PutAppParams{
		Tool: string(a.Tool), ClientID: a.ClientID, Sealed: a.Sealed, UpdatedBy: a.UpdatedBy, UpdatedAt: a.UpdatedAt,
	})
}

func toApp(r gen.MeetingsApp) meetings.App {
	return meetings.App{Tool: meetings.Tool(r.Tool), ClientID: r.ClientID, Sealed: r.Sealed, UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt}
}

// App implements meetings.Store.
func (s *Store) App(ctx context.Context, tool meetings.Tool) (meetings.App, error) {
	r, err := s.q(ctx).App(ctx, string(tool))
	if err != nil {
		return meetings.App{}, mapErr(err)
	}
	return toApp(r), nil
}

// Apps implements meetings.Store.
func (s *Store) Apps(ctx context.Context) ([]meetings.App, error) {
	rows, err := s.q(ctx).Apps(ctx)
	return mapRows(rows, err, toApp)
}

// DeleteApp implements meetings.Store: a feed's foreign key
// refuses it while a channel is connected.
func (s *Store) DeleteApp(ctx context.Context, tool meetings.Tool) error {
	n, err := s.q(ctx).DeleteApp(ctx, string(tool))
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23503" {
		return fmt.Errorf("%w: a channel is connected to the meeting tool", meetings.ErrConflict)
	}
	return one(n, err)
}

func toFeed(r gen.MeetingsFeed) meetings.Feed {
	return meetings.Feed{
		ID: r.ID, ChannelID: r.ChannelID, Tool: meetings.Tool(r.Tool), AccountID: r.AccountID, AssistantID: maybe.Value(r.AssistantID),
		AssistantKeyID: maybe.Value(r.AssistantKeyID), MeetingID: maybe.Value(r.MeetingID), RemoteUserID: r.RemoteUserID, Sealed: r.Sealed, ExpiresAt: r.ExpiresAt,
		RefreshedAt: r.RefreshedAt, RefusedAt: r.RefusedAt, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
	}
}

// InsertFeed implements meetings.Store.
func (s *Store) InsertFeed(ctx context.Context, f meetings.Feed) error {
	return mapErr(s.q(ctx).InsertFeed(ctx, gen.InsertFeedParams{
		ID: f.ID, ChannelID: f.ChannelID, Tool: string(f.Tool), AccountID: f.AccountID, AssistantID: ptr(f.AssistantID), MeetingID: ptr(f.MeetingID),
		RemoteUserID: f.RemoteUserID, Sealed: f.Sealed, ExpiresAt: f.ExpiresAt, RefreshedAt: f.RefreshedAt, CreatedBy: f.CreatedBy, CreatedAt: f.CreatedAt,
	}))
}

// Feed implements meetings.Store.
func (s *Store) Feed(ctx context.Context, id uuid.UUID) (meetings.Feed, error) {
	r, err := s.q(ctx).Feed(ctx, id)
	if err != nil {
		return meetings.Feed{}, mapErr(err)
	}
	return toFeed(r), nil
}

// FeedsOfChannel implements meetings.Store.
func (s *Store) FeedsOfChannel(ctx context.Context, channelID uuid.UUID) ([]meetings.Feed, error) {
	rows, err := s.q(ctx).FeedsOfChannel(ctx, channelID)
	return mapRows(rows, err, toFeed)
}

// FeedsOfUser implements meetings.Store.
func (s *Store) FeedsOfUser(ctx context.Context, tool meetings.Tool, user string) ([]meetings.Feed, error) {
	rows, err := s.q(ctx).FeedsOfUser(ctx, gen.FeedsOfUserParams{Tool: string(tool), RemoteUserID: user})
	return mapRows(rows, err, toFeed)
}

// FeedsCreatedBy implements meetings.Store.
func (s *Store) FeedsCreatedBy(ctx context.Context, creatorID uuid.UUID) ([]meetings.Feed, error) {
	rows, err := s.q(ctx).FeedsCreatedBy(ctx, creatorID)
	return mapRows(rows, err, toFeed)
}

// UpdateFeed implements meetings.Store.
func (s *Store) UpdateFeed(ctx context.Context, f meetings.Feed) error {
	return one(s.q(ctx).UpdateFeed(ctx, gen.UpdateFeedParams{
		ID: f.ID, AssistantID: ptr(f.AssistantID), AssistantKeyID: ptr(f.AssistantKeyID), MeetingID: ptr(f.MeetingID),
	}))
}

// RefreshFeed implements meetings.Store: the row stays locked
// while renew runs, so a second refresh waits and reads the new tokens.
func (s *Store) RefreshFeed(ctx context.Context, id uuid.UUID, renew func(meetings.Feed) (*meetings.Feed, error)) (meetings.Feed, error) {
	var out meetings.Feed
	err := s.InTx(ctx, func(ctx context.Context, st meetings.Store) error {
		tx, _ := st.(*Store) // InTx hands over a *Store
		r, err := tx.q(ctx).MeetingFeedForUpdate(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		out = toFeed(r)
		next, err := renew(out)
		if err != nil || next == nil {
			return err
		}
		out.Sealed, out.ExpiresAt, out.RefreshedAt, out.RefusedAt = next.Sealed, next.ExpiresAt, next.RefreshedAt, nil
		return tx.q(ctx).SetMeetingTokens(ctx, gen.SetMeetingTokensParams{ID: id, Sealed: out.Sealed, ExpiresAt: out.ExpiresAt, RefreshedAt: out.RefreshedAt})
	})
	return out, err
}

// DeleteFeed implements meetings.Store; its imports go by the
// foreign key.
func (s *Store) DeleteFeed(ctx context.Context, id uuid.UUID) error {
	return one(s.q(ctx).DeleteFeed(ctx, id))
}

func toImport(r gen.MeetingsImport) meetings.Import {
	return meetings.Import{
		ID: r.ID, FeedID: r.FeedID, ChannelID: r.ChannelID, MeetingID: r.MeetingID, KeyID: maybe.Value(r.KeyID), Status: meetings.ImportStatus(r.Status),
		Attempts: int(r.Attempts), Error: maybe.Value(r.Error), MessageID: maybe.Value(r.MessageID), Instance: maybe.Value(r.Instance),
		NextAttemptAt: r.NextAttemptAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// InsertImport implements meetings.Store.
func (s *Store) InsertImport(ctx context.Context, i meetings.Import) (bool, error) {
	n, err := s.q(ctx).InsertImport(ctx, gen.InsertImportParams{
		ID: i.ID, FeedID: i.FeedID, ChannelID: i.ChannelID, MeetingID: i.MeetingID, KeyID: ptr(i.KeyID), Status: string(i.Status),
		NextAttemptAt: i.NextAttemptAt, CreatedAt: i.CreatedAt,
	})
	return n == 1, mapErr(err)
}

// ImportOf implements meetings.Store.
func (s *Store) ImportOf(ctx context.Context, feedID uuid.UUID, meeting string) (meetings.Import, error) {
	r, err := s.q(ctx).ImportOf(ctx, gen.ImportOfParams{FeedID: feedID, MeetingID: meeting})
	if err != nil {
		return meetings.Import{}, mapErr(err)
	}
	return toImport(r), nil
}

// RequeueImport implements meetings.Store.
func (s *Store) RequeueImport(ctx context.Context, id, keyID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).RequeueImport(ctx, gen.RequeueImportParams{ID: id, KeyID: ptr(keyID), At: &at})
	return n == 1, err
}

// ClaimDueImport implements meetings.Store.
func (s *Store) ClaimDueImport(ctx context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (meetings.Import, bool, error) {
	rows, err := s.q(ctx).ClaimDueImport(ctx, gen.ClaimDueImportParams{LeaseUntil: &leaseUntil, MessageID: &messageID, Now: &now})
	if err != nil || len(rows) == 0 {
		return meetings.Import{}, false, err
	}
	return toImport(rows[0]), true, nil
}

// FinishImport implements meetings.Store.
func (s *Store) FinishImport(ctx context.Context, i meetings.Import, lease time.Time) error {
	n, err := s.q(ctx).FinishImport(ctx, gen.FinishImportParams{
		ID: i.ID, Status: string(i.Status), Error: ptr(i.Error), NextAttemptAt: i.NextAttemptAt, UpdatedAt: i.UpdatedAt, Lease: &lease,
	})
	if err != nil || n == 1 {
		return err
	}
	if exists, err := s.q(ctx).ImportExists(ctx, i.ID); err != nil || exists {
		return cmp.Or(err, batchworker.ErrLeaseLost)
	}
	return nil
}

// Imports implements meetings.Store.
func (s *Store) Imports(ctx context.Context, feedID, before uuid.UUID, limit int) ([]meetings.Import, error) {
	rows, err := s.q(ctx).Imports(ctx, gen.ImportsParams{FeedID: feedID, ID: before, Limit: safecast.IntToInt32(min(limit, 1000))})
	return mapRows(rows, err, toImport)
}

// DeleteImportsBefore implements meetings.Store.
func (s *Store) DeleteImportsBefore(ctx context.Context, t time.Time) (int64, error) {
	return s.q(ctx).DeleteImportsBefore(ctx, t)
}

func mapRows[R, T any](rows []R, err error, to func(R) T) ([]T, error) {
	if err != nil {
		return nil, err
	}
	out := make([]T, len(rows))
	for i, r := range rows {
		out[i] = to(r)
	}
	return out, nil
}

// RefuseFeed implements meetings.Store; a feed refused already
// keeps its first refusal.
func (s *Store) RefuseFeed(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).RefuseFeed(ctx, gen.RefuseFeedParams{ID: id, RefusedAt: &at})
	return err
}

// FeedsToRefresh implements meetings.Store.
func (s *Store) FeedsToRefresh(ctx context.Context, t time.Time, limit int) ([]meetings.Feed, error) {
	rows, err := s.q(ctx).FeedsToRefresh(ctx, gen.FeedsToRefreshParams{RefreshedAt: t, Limit: safecast.IntToInt32(min(limit, 1000))})
	return mapRows(rows, err, toFeed)
}

// SetImportInstance implements meetings.Store: the unique (feed,
// instance) refuses a second import of an occurrence.
func (s *Store) SetImportInstance(ctx context.Context, id uuid.UUID, instance string) error {
	err := s.q(ctx).SetImportInstance(ctx, gen.SetImportInstanceParams{ID: id, Instance: &instance})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: the feed imports that meeting already", meetings.ErrConflict)
	}
	return err
}

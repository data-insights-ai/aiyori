// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feeds

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
)

// refreshBatch is how many feeds a round of the worker renews at most.
const refreshBatch = 5

// Keep checks that the person who connected f still may: the feed
// reads their account with their sign-in and posts where they read, so
// once they are disabled or no longer read its channel the feed goes
// (ErrFeedOrphaned), as when they disconnect it.
func (s *Service) Keep(ctx context.Context, f meetings.Feed) error {
	p, err := s.Principals.PrincipalOf(ctx, f.CreatedBy, uuid.UUID{})
	if err == nil {
		_, err = s.Chat.Channel(identity.WithPrincipal(ctx, p), f.ChannelID)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrNotFound), meetings.NotReadable(err):
		return errors.Join(meetings.ErrFeedOrphaned, s.removeFeed(ctx, f, s.Chat.DropMember))
	default:
		return err
	}
}

// Refuse marks f refused, so its channel shows that it must be
// connected again; nothing is fetched for it until it is.
func (s *Service) Refuse(ctx context.Context, f meetings.Feed) {
	_ = s.Emit(ctx, meetings.FeedsChanged(f.ChannelID), func(ctx context.Context, tx meetings.Store) error { // best effort: the import still fails
		return tx.RefuseFeed(ctx, f.ID, s.Now())
	})
}

// RefreshFeeds renews the tokens of up to refreshBatch feeds issued
// grants.RenewEvery ago, before the tool lets them lapse; one the tool
// refuses is marked refused.
func (s *Service) RefreshFeeds(ctx context.Context) error {
	feeds, err := s.Store.FeedsToRefresh(ctx, s.Now().Add(-grants.RenewEvery), refreshBatch)
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range feeds {
		client, a, secrets, err := s.AppOf(ctx, f.Tool)
		if err == nil {
			_, err = s.AccessToken(ctx, f, client, meetings.CredentialsOf(a, secrets))
		}
		if errors.Is(err, meetings.ErrGrantRefused) {
			s.Refuse(ctx, f)
			continue
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// AccessToken is the feed's access token, refreshed under the feed's
// lock (grants.Keeper.Access).
func (s *Service) AccessToken(ctx context.Context, f meetings.Feed, client meetings.Client, c meetings.Credentials) (string, error) {
	return s.grants.Access(ctx, client.OAuth(c, s.RedirectURL()), feedRow{s: s, feed: f})
}

// feedRow is a feed as the grant's row: the lock is the feed's row
// (Store.RefreshFeed).
type feedRow struct {
	s    *Service
	feed meetings.Feed
}

func keptOf(f meetings.Feed) grants.Kept {
	return grants.Kept{Sealed: f.Sealed, ExpiresAt: f.ExpiresAt, RefreshedAt: f.RefreshedAt}
}

// Binding implements grants.Row.
func (r feedRow) Binding() []string { return feedBinding(r.feed) }

// Load implements grants.Row.
func (r feedRow) Load(ctx context.Context) (grants.Kept, error) {
	f, err := r.s.Store.Feed(ctx, r.feed.ID)
	return keptOf(f), err
}

// Lock implements grants.Row.
func (r feedRow) Lock(ctx context.Context, renew func(grants.Kept) (*grants.Kept, error)) (grants.Kept, error) {
	f, err := r.s.Store.RefreshFeed(ctx, r.feed.ID, func(cur meetings.Feed) (*meetings.Feed, error) {
		next, err := renew(keptOf(cur))
		if err != nil || next == nil {
			return nil, err
		}
		cur.Sealed, cur.ExpiresAt, cur.RefreshedAt = next.Sealed, next.ExpiresAt, next.RefreshedAt
		return &cur, nil
	})
	return keptOf(f), err
}

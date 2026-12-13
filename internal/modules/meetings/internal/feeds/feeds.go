// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feeds

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Feeds lists a channel's feeds for its owners and admins.
func (s *Service) Feeds(ctx context.Context, channelID uuid.UUID) ([]meetings.Feed, error) {
	if _, err := s.ManageChannel(ctx, channelID); err != nil {
		return nil, err
	}
	feeds, err := s.Store.FeedsOfChannel(ctx, channelID)
	for i := range feeds {
		feeds[i].Sealed = nil
	}
	return feeds, err
}

// Manage loads a feed whose channel the caller manages; anything else is
// ErrNotFound.
func (s *Service) Manage(ctx context.Context, id uuid.UUID) (meetings.Feed, error) {
	f, err := s.Store.Feed(ctx, id)
	if err != nil {
		return meetings.Feed{}, err
	}
	if _, err := s.ManageChannel(ctx, f.ChannelID); err != nil {
		if errors.Is(err, chat.ErrNotFound) {
			return meetings.Feed{}, meetings.ErrNotFound
		}
		return meetings.Feed{}, err
	}
	return f, nil
}

// UpdateFeed replaces a feed's assistant and meeting. The summary
// runs for the person who connected the feed and the transcripts come
// from their account, so only they choose the assistant or widen the
// meetings; others who manage the channel may only narrow it (narrows).
// The key they choose with is kept (AssistantKeyID): the summary does no
// more than it may (ADR 0009).
func (s *Service) UpdateFeed(ctx context.Context, id uuid.UUID, in meetings.FeedSettings) (meetings.Feed, error) {
	f, err := s.Manage(ctx, id)
	if err != nil {
		return meetings.Feed{}, err
	}
	if !ConnectedBy(ctx, f) && !narrows(f, in) {
		return meetings.Feed{}, fmt.Errorf("%w: only the person who connected the feed chooses its assistant or widens its meetings", meetings.ErrForbidden)
	}
	if err := s.feedTarget(ctx, f.ChannelID, in); err != nil {
		return meetings.Feed{}, err
	}
	if ConnectedBy(ctx, f) {
		f.AssistantKeyID = CallerKey(ctx)
	}
	f.AssistantID, f.MeetingID = in.AssistantID, in.MeetingID
	if f.AssistantID == (uuid.UUID{}) {
		f.AssistantKeyID = uuid.UUID{}
	}
	if err := s.Emit(ctx, meetings.FeedsChanged(f.ChannelID), func(ctx context.Context, tx meetings.Store) error { return tx.UpdateFeed(ctx, f) }); err != nil {
		return meetings.Feed{}, err
	}
	s.recordFeed(ctx, audit.MeetingFeedUpdated, f)
	f.Sealed = nil
	return f, nil
}

// DeleteFeed disconnects a channel from a meeting tool: its tokens
// are revoked, best effort, its account leaves the channel and is
// disabled, its import log goes. The transcripts stay in the channel,
// under its retention, like every message.
func (s *Service) DeleteFeed(ctx context.Context, id uuid.UUID) error {
	f, err := s.Manage(ctx, id)
	if err != nil {
		return err
	}
	return s.removeFeed(ctx, f, s.Chat.RemoveMember)
}

// removeFeed deletes f; leave takes its account out of the channel.
func (s *Service) removeFeed(ctx context.Context, f meetings.Feed, leave func(context.Context, uuid.UUID, uuid.UUID) error) error {
	s.revokeFeed(ctx, f)
	if err := s.Emit(ctx, meetings.FeedsChanged(f.ChannelID), func(ctx context.Context, tx meetings.Store) error { return tx.DeleteFeed(ctx, f.ID) }); err != nil {
		return err
	}
	var errs []error
	if err := leave(ctx, f.ChannelID, f.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		errs = append(errs, err)
	}
	if err := s.Accounts.DisableIntegrationAccount(ctx, f.AccountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the feed's account: %w", err))
	}
	s.recordFeed(ctx, audit.MeetingFeedDeleted, f)
	return errors.Join(errs...)
}

// revokeFeed revokes a feed's refresh token, or its access token, at the
// tool; a failure only leaves the grant until it expires there.
func (s *Service) revokeFeed(ctx context.Context, f meetings.Feed) {
	client, a, secrets, err := s.AppOf(ctx, f.Tool)
	if err != nil {
		return
	}
	token := s.grants.Revocable(ctx, f.Sealed, feedBinding(f))
	if token == "" {
		return
	}
	_ = client.Revoke(ctx, meetings.CredentialsOf(a, secrets), token) // best effort, as the connectors' revocation
}

// FeedImports is a feed with the imports its log still holds.
type FeedImports struct {
	Feed    meetings.Feed
	Imports []meetings.Import
}

// FeedsOf lists the feeds an account connected with their imports
// still logged, for its export; no caller is checked.
func (s *Service) FeedsOf(ctx context.Context, creatorID uuid.UUID) ([]FeedImports, error) {
	feeds, err := s.Store.FeedsCreatedBy(ctx, creatorID)
	if err != nil {
		return nil, err
	}
	out := make([]FeedImports, len(feeds))
	for n, f := range feeds {
		imports, err := s.Store.Imports(ctx, f.ID, uuid.Max(), maxExportedImports)
		if err != nil {
			return nil, err
		}
		f.Sealed = nil
		out[n] = FeedImports{Feed: f, Imports: imports}
	}
	return out, nil
}

// maxExportedImports bounds a feed's imports in an export; the log keeps
// 30 days.
const maxExportedImports = 1000

// RemoveFeedsOf deletes the feeds a deleted account connected, as
// DeleteFeed does; the transcripts stay in their channels, as the
// account's own messages do (docs/adr/0016-retention-and-personal-data.md).
// No caller is checked.
func (s *Service) RemoveFeedsOf(ctx context.Context, creatorID uuid.UUID) error {
	feeds, err := s.Store.FeedsCreatedBy(ctx, creatorID)
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range feeds {
		errs = append(errs, s.removeFeed(ctx, f, s.Chat.DropMember))
	}
	return errors.Join(errs...)
}

// ConnectedBy tells whether the caller connected the feed.
func ConnectedBy(ctx context.Context, f meetings.Feed) bool {
	p, err := identity.PrincipalFrom(ctx)
	return err == nil && p.UserID == f.CreatedBy
}

// CallerKey is the API key the caller acts with; zero for a browser
// session.
func CallerKey(ctx context.Context) uuid.UUID {
	p, _ := identity.PrincipalFrom(ctx)
	return p.KeyID
}

// narrows tells whether in only takes from what f does: it keeps or drops
// the assistant, and keeps the meeting or limits every meeting to one.
func narrows(f meetings.Feed, in meetings.FeedSettings) bool {
	assistant := in.AssistantID == f.AssistantID || in.AssistantID == uuid.UUID{}
	meeting := in.MeetingID == f.MeetingID || f.MeetingID == "" && in.MeetingID != ""
	return assistant && meeting
}

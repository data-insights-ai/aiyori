// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// The bounds of following a call: how long after its link was made its
// one meeting may be held and its transcripts still come in, how long before its subscription lapses it
// is renewed (at most half its lifetime), how long a failed attempt waits
// and how many calls a round takes.
const (
	FollowFor   = 30 * 24 * time.Hour
	RenewAhead  = 24 * time.Hour
	retryAfter  = 15 * time.Minute
	followBatch = 5
)

// following are the settings of a tool whose calls in channel are
// followed, with its Follower; false when they are not: the tool brings
// no transcripts, its admin named no topic, or the conversation is
// direct.
func (s *Service) following(ctx context.Context, tool meetings.Tool, channel chat.ChannelView) (meetings.CallSettings, meetings.Follower, bool, error) {
	f, ok := s.FollowerOf(tool)
	if !ok || channel.Kind == chat.KindDirect {
		return meetings.CallSettings{}, nil, false, nil
	}
	c, err := s.Store.CallSettings(ctx, tool)
	if errors.Is(err, meetings.ErrNotFound) {
		return meetings.CallSettings{}, nil, false, nil
	}
	return c, f, c.Transcripts(), err
}

// prepareFollow makes sure, once the call is posted, that the account
// that posts the transcripts is a member of the channel, added by the
// caller.
func (s *Service) prepareFollow(ctx context.Context, c meetings.CallSettings, channelID uuid.UUID) error {
	account := c.AccountID
	if account == (uuid.UUID{}) {
		return fmt.Errorf("%w: no account posts the calls' transcripts", meetings.ErrUnavailable)
	}
	if c, err := s.Chat.Channel(meetings.AsAccount(ctx, account), channelID); err == nil && c.Role != "" {
		return nil
	}
	_, err := s.Chat.AddMember(ctx, channelID, account)
	return err
}

// follow stores a call posted in channelID as followed, with the
// posting account in the channel: the worker subscribes to its events
// (FollowCalls).
func (s *Service) follow(ctx context.Context, p identity.Principal, channelID uuid.UUID, call meetings.Call) error {
	if call.Space == "" {
		return fmt.Errorf("%w: the call has no space to follow", meetings.ErrUnavailable)
	}
	c, err := s.Store.CallSettings(ctx, call.Tool)
	if err != nil {
		return err
	}
	if err := s.prepareFollow(ctx, c, channelID); err != nil {
		return err
	}
	now := s.Now()
	_, err = s.Store.InsertCall(ctx, meetings.FollowedCall{
		ID: uuid.NewV7(), UserID: p.UserID, Tool: call.Tool, Account: call.Account, ChannelID: channelID, KeyID: p.KeyID, Space: call.Space, Title: call.Title,
		DueAt: now, FollowUntil: now.Add(FollowFor), CreatedAt: now,
	})
	if err == nil {
		s.Wake()
	}
	return err
}

// FollowCalls is a round of the worker: it subscribes to the events of
// up to followBatch calls that have no subscription yet and renews those
// that lapse within RenewAhead, with their person's grant; a failure
// tries again after retryAfter. A call whose tool brings no transcripts
// any more, or whose person no longer reads its channel, is no longer
// followed. Calls followed FollowFor go.
func (s *Service) FollowCalls(ctx context.Context) error {
	now := s.Now()
	list, err := s.Store.CallsDue(ctx, now, followBatch)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		sub, err := s.subscribe(ctx, c)
		switch {
		case err == nil:
			errs = append(errs, s.Store.SetCallSubscription(ctx, c.ID, sub, renewAt(now, sub.Expires)))
		case meetings.IsNotConnected(err):
			// It ends with its account's connection.
			errs = append(errs, s.Store.DeleteCall(ctx, c.ID))
		case errors.Is(err, errStop), errors.Is(err, meetings.ErrInvalidInput):
			errs = append(errs, s.Store.DeleteCall(ctx, c.ID))
		default:
			errs = append(errs, fmt.Errorf("follow call %s: %w", c.ID, err), s.Store.DelayCall(ctx, c.ID, now.Add(retryAfter)))
		}
	}
	if _, err := s.Store.DeleteCallsBefore(ctx, now); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// subscribe subscribes to the call's transcripts or renews its
// subscription; one that lapsed is made anew.
func (s *Service) subscribe(ctx context.Context, c meetings.FollowedCall) (meetings.Subscription, error) {
	settings, err := s.Store.CallSettings(ctx, c.Tool)
	if err != nil && !errors.Is(err, meetings.ErrNotFound) {
		return meetings.Subscription{}, err
	}
	f, ok := s.FollowerOf(c.Tool)
	if !ok || !settings.Transcripts() {
		return meetings.Subscription{}, meetings.Invalid("tool", "a meeting tool whose calls' transcripts come in")
	}
	if err := s.reads(ctx, c); err != nil {
		return meetings.Subscription{}, err
	}
	as, err := s.conns.ActorOf(ctx, c.UserID, c.Tool, c.Account)
	if err != nil {
		return meetings.Subscription{}, err
	}
	if c.Subscription != "" {
		sub, err := f.Renew(ctx, as, c.Subscription)
		if !errors.Is(err, meetings.ErrNotFound) {
			return sub, err
		}
	}
	return f.Subscribe(ctx, as, c.Space, settings.Push.Topic)
}

// renewAt is when a subscription that lapses at expires is renewed:
// RenewAhead before, or halfway when it lasts less than twice that.
func renewAt(now, expires time.Time) time.Time {
	return expires.Add(-min(RenewAhead, expires.Sub(now)/2))
}

// errStop ends following a call whose person no longer reads its channel.
var errStop = errors.New("the person no longer reads the call's channel")

// reads is nil when the person who started c still reads its channel,
// which takes new messages; errStop when not.
func (s *Service) reads(ctx context.Context, c meetings.FollowedCall) error {
	p, err := s.Principals.PrincipalOf(ctx, c.UserID, uuid.UUID{})
	if errors.Is(err, identity.ErrNotFound) {
		return errStop
	}
	if err != nil {
		return err
	}
	ch, err := s.Chat.Channel(identity.WithPrincipal(ctx, p), c.ChannelID)
	if meetings.NotReadable(err) || err == nil && ch.Archived() {
		return errStop
	}
	return err
}

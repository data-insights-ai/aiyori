// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// NewChannel is what a person asks for when creating a channel.
type NewChannel struct {
	Name  string
	Kind  chat.Kind
	Topic string
	// Encrypted makes the channel end-to-end encrypted for good; only a
	// private channel may be (docs/adr/0006-end-to-end-encryption.md).
	Encrypted bool
}

// CreateChannel creates a public or private channel; the caller owns it.
func (s *Service) CreateChannel(ctx context.Context, req NewChannel) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if p.Limited() { // the key could not reach the channel it creates
		return chat.ChannelView{}, chat.ErrForbidden
	}
	if req.Kind != chat.KindPublic && req.Kind != chat.KindPrivate {
		return chat.ChannelView{}, fmt.Errorf("%w: kind: public or private", chat.ErrInvalidInput)
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if !rules.ChannelCreation.Allows(p) {
		return chat.ChannelView{}, fmt.Errorf("%w: only admins create channels in this workspace", chat.ErrForbidden)
	}
	// A person's service account is only in channels its owner is in
	// (addMember): a channel it created would hold it alone.
	switch owner, err := s.k.Accounts().ServiceAccountOwner(ctx, p.UserID); {
	case err != nil:
		return chat.ChannelView{}, fmt.Errorf("look up the account's owner: %w", err)
	case owner != (uuid.UUID{}):
		return chat.ChannelView{}, fmt.Errorf("%w: a person's service account creates no channel; its owner adds it to theirs", chat.ErrForbidden)
	}
	name, err := chat.NormalizeChannelName(req.Name)
	if err != nil {
		return chat.ChannelView{}, err
	}
	topic, err := chat.NormalizeTopic(req.Topic)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if err := s.mayEncrypt(ctx, req); err != nil {
		return chat.ChannelView{}, err
	}
	now := s.k.Now()
	c := chat.Channel{
		ID: uuid.NewV7(), Kind: req.Kind, Name: name, Topic: topic, CreatedBy: p.UserID, CreatedAt: now,
		AssistantMode: chat.AssistantMention, Encrypted: req.Encrypted, Posting: chat.DefaultPosting(), LinkPreviews: true,
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := tx.InsertChannel(ctx, c); err != nil {
			return err
		}
		owner := chat.Member{ChannelID: c.ID, UserID: p.UserID, Role: chat.RoleOwner, JoinedAt: now}
		events.ToMembers([]chat.Member{owner})
		if c.Kind == chat.KindPublic {
			events.Add(chat.Event{Type: chat.ChannelsChanged, Topic: chat.PublicChannels, ChannelID: c.ID})
		}
		return tx.InsertMember(ctx, owner)
	})
	if err != nil {
		return chat.ChannelView{}, err
	}
	s.k.Record(ctx, p, audit.ChannelCreated, chat.ChannelTarget(c.ID), map[string]string{"kind": string(c.Kind), "encrypted": strconv.FormatBool(c.Encrypted)})
	return chat.ChannelView{Channel: c, Role: chat.RoleOwner}, nil
}

// mayEncrypt refuses an encrypted channel that is not private, and any
// while the workspace has no encryption or a legal hold forbids it.
func (s *Service) mayEncrypt(ctx context.Context, req NewChannel) error {
	if !req.Encrypted {
		return nil
	}
	if req.Kind != chat.KindPrivate {
		return fmt.Errorf("%w: encrypted: only a private channel", chat.ErrInvalidInput)
	}
	return s.k.MayEncrypt(ctx)
}

// OpenDirect returns the direct conversation of the caller with others,
// creating it the first time. The same people always get the same one.
// Naming only the caller opens their notes to self, a conversation of
// one, as in Slack.
func (s *Service) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	people, key := chat.DirectKey(append(slices.Clone(others), p.UserID))
	if len(others) == 0 || len(people) > 8 {
		return chat.ChannelView{}, fmt.Errorf("%w: userIds: 1 to 7 other people, or yourself alone", chat.ErrInvalidInput)
	}
	if err := s.k.Directable(ctx, people); err != nil {
		return chat.ChannelView{}, err
	}
	if c, err := s.store.ChannelByDirectKey(ctx, key); err == nil {
		if !p.Reaches(c.ID) {
			return chat.ChannelView{}, chat.ErrForbidden
		}
		// Opening a conversation one closed shows it again, as in Slack.
		return chat.ChannelView{Channel: c, Role: chat.RoleMember}, s.k.Show(ctx, c.ID, p.UserID)
	} else if !errors.Is(err, chat.ErrNotFound) {
		return chat.ChannelView{}, err
	}
	if p.Limited() { // a new conversation lies outside every key's list
		return chat.ChannelView{}, chat.ErrForbidden
	}
	now := s.k.Now()
	c := chat.NewDirect(key, p.UserID, now)
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := tx.InsertChannel(ctx, c); err != nil {
			return err
		}
		for _, id := range people {
			m := chat.Member{ChannelID: c.ID, UserID: id, Role: chat.RoleMember, JoinedAt: now}
			if err := tx.InsertMember(ctx, m); err != nil {
				return err
			}
			events.ToMembers([]chat.Member{m})
		}
		return nil
	})
	if errors.Is(err, chat.ErrConflict) { // opened by someone else at the same moment
		existing, err := s.store.ChannelByDirectKey(ctx, key)
		return chat.ChannelView{Channel: existing, Role: chat.RoleMember}, err
	}
	if err != nil {
		return chat.ChannelView{}, err
	}
	s.k.Record(ctx, p, audit.ChannelCreated, chat.ChannelTarget(c.ID), map[string]string{"kind": string(c.Kind), "members": strconv.Itoa(len(people))})
	return chat.ChannelView{Channel: c, Role: chat.RoleMember}, nil
}

// MaxChannelLookup is the most channels one Channels call names.
const MaxChannelLookup = 100

// Channels returns the channels of ids the caller reads, as Channel
// does, without NotifyAll; one they do not read, outside a limited key's
// reach, or of no id is left out, so an id reveals nothing.
func (s *Service) Channels(ctx context.Context, ids []uuid.UUID) ([]chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > MaxChannelLookup {
		return nil, fmt.Errorf("%w: id: 1 to %d channels", chat.ErrInvalidInput, MaxChannelLookup)
	}
	reached := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !p.Reaches(id) })
	if len(reached) == 0 {
		return []chat.ChannelView{}, nil
	}
	return s.store.ReadableChannels(ctx, p.UserID, reached, p.ReadsPublic())
}

// MyChannels lists the conversations the caller is in; with readableBy
// only those that account reads too, so the keys form offers a service
// account only channels it can use. Membership is what each conversation's
// member list shows the caller anyway.
func (s *Service) MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[chat.ChannelView]{}, err
	}
	limit = paging.Limit(limit)
	publicReads := false
	if readableBy != nil {
		guests, err := s.k.Accounts().Guests(ctx, []uuid.UUID{*readableBy})
		if err != nil {
			return chat.Page[chat.ChannelView]{}, fmt.Errorf("check guests: %w", err)
		}
		publicReads = len(guests) == 0
	}
	channels, err := s.mine(ctx, Memberships{
		User: p.UserID, Reach: p.Channels, ReadableBy: readableBy, PublicReads: publicReads, After: after, Limit: limit + 1,
	})
	if err != nil {
		return chat.Page[chat.ChannelView]{}, err
	}
	return chat.PageOf(channels, limit, func(c chat.ChannelView) uuid.UUID { return c.ID }), nil
}

// MaxByID is how many conversations MyChannelsByID names at once.
const MaxByID = 100

// MyChannelsByID lists those of ids the caller is in, as MyChannels shows
// them; one they are not in, or one beyond a limited key's channels, is
// left out. A client refetches the conversations an event names with it,
// not its whole list (ADR 0032).
func (s *Service) MyChannelsByID(ctx context.Context, ids []uuid.UUID) ([]chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) > MaxByID {
		return nil, fmt.Errorf("%w: at most %d conversations", chat.ErrInvalidInput, MaxByID)
	}
	reach := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !p.Reaches(id) })
	if len(reach) == 0 {
		return []chat.ChannelView{}, nil
	}
	return s.mine(ctx, Memberships{User: p.UserID, Reach: reach, Limit: len(reach)})
}

// mine reads the caller's conversations (l) as
// their list shows them: a direct conversation's deactivation, and no
// mentions of everyone where the person ignores them.
func (s *Service) mine(ctx context.Context, l Memberships) ([]chat.ChannelView, error) {
	channels, err := s.store.ChannelsOfUser(ctx, l)
	if err != nil {
		return nil, err
	}
	if err := s.k.MarkDeactivated(ctx, l.User, channels); err != nil {
		return nil, err
	}
	ignored, err := s.k.BroadcastIgnorers().BroadcastsIgnoredBy(ctx, l.User)
	if err != nil {
		return nil, fmt.Errorf("broadcast ignorers: %w", err)
	}
	for i := range channels {
		// Mentions of everyone where the person ignores them tell them
		// nothing: the message stays unread, no mention of theirs.
		if slices.Contains(ignored, channels[i].ID) {
			channels[i].Broadcasts = 0
		}
	}
	return channels, nil
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package relayed is chat's side of a shared channel's copies: finding a
// relayed message's copy, editing it as the other side changed it,
// clearing a removed author's name and forgetting what retention
// deleted, for the integrations module. Messages are relayed with Post
// (NewMessage.Origin), EditRelayed and Delete as the account the other
// organization posts as, so this side's rules hold for them as for anyone
// (docs/adr/0017-shared-channels-and-link-previews.md). It builds on
// chat's kernel (chat.Kernel).
package relayed

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what the relayed copies need of chat's database: chat's store
// with the copies' origins; chat's postgres store implements it.
type Store interface {
	chat.Store
	// MessageByOrigin finds the copy of a relayed message by its id on the
	// other side of the channel.
	MessageByOrigin(ctx context.Context, channelID, originID uuid.UUID) (chat.Message, error)
	// ForgetOriginAuthor clears the origin author of authorID's copies in
	// the channel written by originAuthorID, and returns how many.
	ForgetOriginAuthor(ctx context.Context, channelID, authorID, originAuthorID uuid.UUID) (int64, error)
	// OriginExpired reports whether retention deleted the copy of originID.
	OriginExpired(ctx context.Context, channelID, originID uuid.UUID) (bool, error)
	// DeleteExpiredOrigins forgets them for the channel.
	DeleteExpiredOrigins(ctx context.Context, channelID uuid.UUID) error
}

// MessageByOrigin returns the copy of the message originID names on the
// other side of a shared channel, with its text, for whoever reads the
// channel, or an agent that is no member whose grant reads the copy;
// ErrNotFound when it was not relayed or the caller does not read it.
func (s *Service) MessageByOrigin(ctx context.Context, channelID, originID uuid.UUID) (chat.MessageView, error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return chat.MessageView{}, err
	}
	m, err := s.store.MessageByOrigin(ctx, channelID, originID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if !a.Reads(m) {
		return chat.MessageView{}, chat.ErrNotFound
	}
	views, err := s.k.WithText(ctx, a.Channel, []chat.Message{m})
	if err != nil {
		return chat.MessageView{}, err
	}
	return views[0], nil
}

// ForgetOriginAuthor clears the name of a removed author from the copies
// of their messages that the caller relayed into the channel; the
// messages stay, as a removed account's do. Screens showing the channel
// refetch it.
func (s *Service) ForgetOriginAuthor(ctx context.Context, channelID, originAuthorID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		n, err := tx.ForgetOriginAuthor(ctx, channelID, a.Caller.UserID, originAuthorID)
		if err == nil && n > 0 {
			events.Add(chat.ChannelEvent(chat.MessagesExpired, channelID))
		}
		return err
	})
}

// EditRelayed replaces the text of a relayed message's copy with what the
// other side changed at changedAt, as Edit does for the caller (the
// account the other side posts as); a change not newer than the copy's
// is not applied, so an older edit that arrives late loses. noPreviews is
// the origin's decision as of the change (Message.NoPreviews).
func (s *Service) EditRelayed(ctx context.Context, messageID uuid.UUID, markdown string, changedAt time.Time, noPreviews bool) error {
	_, err := s.messages.EditGuarded(ctx, messageID, &markdown, func(ctx context.Context, tx chat.Store, locked chat.Message) error {
		if !locked.Relayed() || !changedAt.After(locked.Origin.ChangedAt) {
			return errStale
		}
		if err := tx.SetOriginChangedAt(ctx, messageID, changedAt); err != nil {
			return err
		}
		return tx.SetNoPreviews(ctx, messageID, noPreviews)
	})
	if errors.Is(err, errStale) {
		return nil
	}
	return err
}

// errStale ends an edit of a relayed copy that is older than the copy.
var errStale = errors.New("chat: an older change of a relayed message")

// OriginExpired reports whether retention deleted the copy of the message
// originID names on the other side of the channel, so it is not posted
// again; for whoever reads the channel.
func (s *Service) OriginExpired(ctx context.Context, channelID, originID uuid.UUID) (bool, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return false, err
	}
	return s.store.OriginExpired(ctx, channelID, originID)
}

// ForgetExpiredOrigins drops what retention deleted of the channel's
// relayed messages once the channel is no longer shared: no edit can come
// for them any more. It checks no caller; the integrations module calls
// it when a share ends.
func (s *Service) ForgetExpiredOrigins(ctx context.Context, channelID uuid.UUID) error {
	return s.store.DeleteExpiredOrigins(ctx, channelID)
}

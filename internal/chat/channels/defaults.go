// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// JoinDefaults makes a new account a member of every default channel that
// is not archived, as if they had joined it; internal/app calls it when
// identity reports a new person (account.created, through the outbox, so
// it runs again after a failure). A guest joins none (ADR 0019): it is in
// the channels of its invitation only. It checks no caller: the account
// is new and the channels are public.
func (s *Service) JoinDefaults(ctx context.Context, userID uuid.UUID) error {
	guests, err := s.k.Accounts().Guests(ctx, []uuid.UUID{userID})
	if err != nil || len(guests) > 0 {
		return err
	}
	channels, err := s.store.DefaultChannels(ctx)
	if err != nil {
		return fmt.Errorf("default channels: %w", err)
	}
	return s.join(ctx, userID, channels, mayJoin)
}

// AdmitGuest makes a guest a member of the channels its invitation names
// (guest.admitted, through the outbox, so it runs again after a failure);
// an archived or deleted one is left out. It checks no caller: an admin
// who reads every one of them chose them when inviting.
func (s *Service) AdmitGuest(ctx context.Context, userID uuid.UUID, channelIDs []uuid.UUID) error {
	var channels []chat.Channel
	for _, id := range channelIDs {
		c, err := s.store.ChannelByID(ctx, id)
		switch {
		case errors.Is(err, chat.ErrNotFound):
			continue
		case err != nil:
			return err
		}
		channels = append(channels, c)
	}
	return s.join(ctx, userID, channels, mayAdmitGuest)
}

// mayAdmitGuest refuses a guest an archived channel, a direct
// conversation and an encrypted channel, into which only a member brings
// someone (ADR 0006).
func mayAdmitGuest(a chat.Access) error {
	if a.Channel.Archived() || a.Channel.Kind == chat.KindDirect || a.Channel.Encrypted {
		return chat.ErrForbidden
	}
	return nil
}

// join makes the account a member of the channels may admits, as if it
// had joined each; a channel it is in already is left as it is. may runs
// again in each add's transaction (addMember), so a channel archived or
// made private a moment before is left out too.
func (s *Service) join(ctx context.Context, userID uuid.UUID, channels []chat.Channel, may func(chat.Access) error) error {
	self := identity.Principal{UserID: userID}
	for _, c := range channels {
		a := chat.Access{Caller: self, Channel: c}
		if may(a) != nil {
			continue
		}
		if _, err := s.store.Member(ctx, c.ID, userID); err == nil {
			continue
		}
		m := chat.Member{ChannelID: c.ID, UserID: userID, Role: chat.RoleMember, JoinedAt: s.k.Now()}
		switch err := s.addMember(ctx, a, m, may); {
		// Refused, or gone (ErrNotFound) in the transaction: left out as
		// the channels may refused before.
		case errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrNotFound):
			continue
		case err != nil:
			return fmt.Errorf("join %s: %w", c.ID, err)
		}
	}
	return nil
}

// TellDirectPartners tells the other members of the account's direct
// conversations (channels.changed on their own topics) that it was
// disabled, erased or enabled again (account.disabled, account.enabled,
// through the outbox), which may make such a conversation read-only or
// writable; nobody else refetches their conversations. It checks no
// caller: it only announces.
func (s *Service) TellDirectPartners(ctx context.Context, userID uuid.UUID) error {
	direct, err := s.store.DirectChannelsOf(ctx, userID)
	if err != nil || len(direct) == 0 {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, _ Store, events *chat.Events) error {
		for _, c := range direct {
			for _, id := range c.DirectMembers() {
				if id != userID {
					events.Add(chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(id), ChannelID: c.ID})
				}
			}
		}
		return nil
	})
}

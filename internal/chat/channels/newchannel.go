// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

// What creating a channel checks, also for a template's channel part
// (docs/explanation/templates.md): another module previews it before the
// channel exists and takes the channel back when a later part fails.

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// newChannel is the caller and the channel req asks for, once they may
// create it.
func (s *Service) newChannel(ctx context.Context, req NewChannel) (identity.Principal, chat.Channel, error) {
	p, err := s.mayCreate(ctx)
	if err != nil {
		return p, chat.Channel{}, err
	}
	if req.Kind != chat.KindPublic && req.Kind != chat.KindPrivate {
		return p, chat.Channel{}, fmt.Errorf("%w: kind: public or private", chat.ErrInvalidInput)
	}
	name, err := chat.NormalizeChannelName(req.Name)
	if err != nil {
		return p, chat.Channel{}, err
	}
	topic, err := chat.NormalizeTopic(req.Topic)
	if err != nil {
		return p, chat.Channel{}, err
	}
	if err := s.mayEncrypt(ctx, req); err != nil {
		return p, chat.Channel{}, err
	}
	return p, chat.Channel{
		ID: uuid.NewV7(), Kind: req.Kind, Name: name, Topic: topic, CreatedBy: p.UserID, CreatedAt: s.k.Now(),
		AssistantMode: chat.AssistantMention, Encrypted: req.Encrypted, Posting: chat.DefaultPosting(), LinkPreviews: true,
	}, nil
}

// mayCreate is the caller when the workspace lets them create a channel.
func (s *Service) mayCreate(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if p.Limited() { // the key could not reach the channel it creates
		return p, chat.ErrForbidden
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return p, err
	}
	if !rules.ChannelCreation.Allows(p) {
		return p, fmt.Errorf("%w: only admins create channels in this workspace", chat.ErrForbidden)
	}
	// A person's service account is only in channels its owner is in
	// (addMember): a channel it created would hold it alone.
	switch owner, err := s.k.Accounts().ServiceAccountOwner(ctx, p.UserID); {
	case err != nil:
		return p, fmt.Errorf("look up the account's owner: %w", err)
	case owner != (uuid.UUID{}):
		return p, fmt.Errorf("%w: a person's service account creates no channel; its owner adds it to theirs", chat.ErrForbidden)
	}
	return p, nil
}

// CheckNewChannel checks, creating nothing, that CreateChannel would
// create req for the caller, and returns the channel it would create; a
// name another channel has is chat.ErrConflict.
func (s *Service) CheckNewChannel(ctx context.Context, req NewChannel) (chat.Channel, error) {
	_, c, err := s.newChannel(ctx, req)
	if err != nil {
		return chat.Channel{}, err
	}
	taken, err := s.store.ChannelNameTaken(ctx, c.Name)
	if err != nil {
		return chat.Channel{}, err
	}
	if taken {
		return chat.Channel{}, fmt.Errorf("%w: a channel has this name", chat.ErrConflict)
	}
	return c, nil
}

// CheckNewMembers checks, adding nobody, that the caller could add
// userIDs, one after the other, to a channel of their own that in are
// members of already: one that does not exist yet (CheckNewChannel).
func (s *Service) CheckNewMembers(ctx context.Context, userIDs, in []uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if len(userIDs) == 0 {
		return nil
	}
	if err := s.k.Active(ctx, userIDs); err != nil {
		return err
	}
	guests, err := s.k.Accounts().Guests(ctx, userIDs)
	if err != nil {
		return fmt.Errorf("check guests: %w", err)
	}
	if len(guests) > 0 && !p.ActsAsAdmin() {
		return chat.ErrForbidden
	}
	in = append(slices.Clone(in), p.UserID)
	for _, id := range userIDs {
		owner, err := s.k.Accounts().ServiceAccountOwner(ctx, id)
		if err != nil {
			return fmt.Errorf("look up the account's owner: %w", err)
		}
		if owner != (uuid.UUID{}) && !slices.Contains(in, owner) {
			return errOwnerElsewhere
		}
		in = append(in, id)
	}
	return nil
}

// DiscardChannel takes back a channel the caller just created: it is archived,
// as chat deletes none, and gives its name back, so that the caller can
// create the same channel again.
func (s *Service) DiscardChannel(ctx context.Context, channelID uuid.UUID) error {
	c, err := s.store.ChannelByID(ctx, channelID)
	if err != nil {
		return err
	}
	name, archived := discardedName(c), true
	_, err = s.UpdateChannel(ctx, channelID, ChannelChange{Name: &name, Archived: &archived})
	return err
}

// discardedName is c's name with the random end of its id, within the
// longest name a channel may have.
func discardedName(c chat.Channel) string {
	id := c.ID.String()
	end := "-" + id[len(id)-12:]
	return c.Name[:min(len(c.Name), maxChannelName-len(end))] + end
}

// maxChannelName is the longest name chat.NormalizeChannelName takes.
const maxChannelName = 80

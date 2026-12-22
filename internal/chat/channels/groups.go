// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// AtOnce is how many people of a group one transaction adds to a channel
// or takes out: it holds the channel, and posting there waits for it.
const AtOnce = 25

// AddGroup adds the members of a group who are not in the channel yet,
// once, as AddMember adds one; the channel keeps no link to the group. It
// adds them AtOnce at a time, so a failure keeps those added before it,
// and asking again adds the rest. It returns the members it added.
func (s *Service) AddGroup(ctx context.Context, channelID, groupID uuid.UUID) ([]chat.Member, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if err := mayAdd(a); err != nil {
		return nil, err
	}
	members, err := s.k.GroupMembers(ctx, []uuid.UUID{groupID})
	if err != nil {
		return nil, fmt.Errorf("read the group: %w", err)
	}
	if _, ok := members[groupID]; !ok {
		return nil, fmt.Errorf("%w: groupId: no such group", chat.ErrInvalidInput)
	}
	present, err := s.store.MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	now := s.k.Now()
	var added []chat.Member
	for _, id := range members[groupID] {
		if !slices.ContainsFunc(present, func(m chat.Member) bool { return m.UserID == id }) {
			added = append(added, chat.Member{ChannelID: channelID, UserID: id, Role: chat.RoleMember, JoinedAt: now})
		}
	}
	if len(added) == 0 {
		return []chat.Member{}, nil
	}
	stored := make([]chat.Member, 0, len(added))
	for some := range slices.Chunk(added, AtOnce) {
		in, err := s.insertMembers(ctx, a, some)
		if err != nil {
			return nil, err
		}
		for _, m := range in {
			s.k.Record(ctx, a.Caller, audit.MemberAdded, chat.MemberTarget(channelID, m.UserID), map[string]string{"role": string(m.Role), "group": groupID.String()})
		}
		stored = append(stored, in...)
	}
	return stored, nil
}

// insertMembers stores the members in one transaction, once the caller of
// a may still add them (mayAdd, stillMay), records each in a system
// message, tells the channel and each of them, and returns those it
// stored: one who joined since the members were read is no news.
func (s *Service) insertMembers(ctx context.Context, a chat.Access, members []chat.Member) ([]chat.Member, error) {
	var stored []chat.Member
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := stillMay(ctx, tx, a, mayAdd); err != nil {
			return err
		}
		stored = stored[:0]
		for _, m := range members {
			inserted, err := tx.InsertNewMember(ctx, m)
			if err != nil {
				return err
			}
			if !inserted {
				continue
			}
			author, system := chat.Membership(ctx, m.UserID, true)
			if err := chat.PostSystem(ctx, tx, m.ChannelID, author, m.JoinedAt, system); err != nil {
				return err
			}
			ev := chat.ChannelEvent(chat.MemberAdded, m.ChannelID)
			ev.UserID = m.UserID
			events.Add(ev)
			stored = append(stored, m)
		}
		events.ToMembers(stored)
		return nil
	})
	return stored, err
}

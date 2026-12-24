// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

// The lists of channels: those an account is in or reads, those two
// people share, and the directory to browse.

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// SharedChannels implements chat.Store.
func (s *Store) SharedChannels(_ context.Context, userID, otherID uuid.UUID, reach []uuid.UUID, after uuid.UUID, limit int) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		_, mine := s.data.members[[2]uuid.UUID{c.ID, userID}]
		_, theirs := s.data.members[[2]uuid.UUID{c.ID, otherID}]
		if mine && theirs && reaches(reach, c.ID) && c.Kind != chat.KindDirect && c.ArchivedAt == nil && c.ID.Compare(after) > 0 {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// DirectChannelsOf implements channels.Store.
func (s *Store) DirectChannelsOf(_ context.Context, userID uuid.UUID) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		if _, member := s.data.members[[2]uuid.UUID{c.ID, userID}]; c.Kind == chat.KindDirect && member {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// ChannelsObservedBy implements chat.Store.
func (s *Store) ChannelsObservedBy(_ context.Context, userID uuid.UUID) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		if c.ObserverID == userID && userID != (uuid.UUID{}) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// SetObservePause implements chat.Store.
func (s *Store) SetObservePause(_ context.Context, channelID uuid.UUID, p chat.ObservePause) error {
	defer s.lock()()
	c, ok := s.data.channels[channelID]
	if !ok {
		return chat.ErrNotFound
	}
	p.RefusedAt = time.Time{}
	c.ObservePause = p
	s.data.channels[channelID] = c
	return nil
}

// LiftObservePause implements chat.Store.
func (s *Store) LiftObservePause(_ context.Context, channelID uuid.UUID, at time.Time) error {
	defer s.lock()()
	c, ok := s.data.channels[channelID]
	if !ok {
		return chat.ErrNotFound
	}
	c.ObservePause, c.ObservePauseLiftedAt = chat.ObservePause{}, at
	s.data.channels[channelID] = c
	return nil
}

// ChannelsPausedForBilling implements chat.Store.
func (s *Store) ChannelsPausedForBilling(_ context.Context, now time.Time) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		if (c.ObservePause.Reason == chat.PauseSpendingLimit || c.ObservePause.Reason == chat.PauseBilling) && c.ObservePause.Paused(now) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// ChannelNameTaken implements channels.Store.
func (s *Store) ChannelNameTaken(_ context.Context, name string) (bool, error) {
	defer s.lock()()
	for _, c := range s.data.channels {
		if c.Kind != chat.KindDirect && c.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// DefaultChannels implements chat.Store.
func (s *Store) DefaultChannels(context.Context) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		if c.Default && !c.Archived() {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// Directory implements chat.Store.
func (s *Store) Directory(_ context.Context, l channels.DirectoryListing) ([]channels.ListedChannel, error) {
	defer s.lock()()
	text := strings.ToLower(l.Text)
	var out []channels.ListedChannel
	for _, c := range s.data.channels {
		_, joined := s.data.members[[2]uuid.UUID{c.ID, l.Caller}]
		if !listed(l, c, joined) || !reaches(l.Reach, c.ID) || (l.Label != uuid.UUID{} && !s.data.labels.has(c.ID, l.Label)) ||
			(!strings.Contains(c.Name, text) && !strings.Contains(strings.ToLower(c.Topic), text)) {
			continue
		}
		v := channels.ListedChannel{Channel: c, Members: s.countMembers(c.ID)}
		if m, ok := s.data.members[[2]uuid.UUID{c.ID, l.Caller}]; ok {
			v.Role = m.Role
		}
		out = append(out, v)
	}
	order := directoryOrder(l.Sort)
	slices.SortFunc(out, order)
	if l.After != nil {
		// Behind the cursor's key in the order, as PostgreSQL compares it.
		cursor := channels.ListedChannel{ID: l.After.ID, Name: l.After.Name, Members: l.After.Members}
		out = slices.DeleteFunc(out, func(c channels.ListedChannel) bool { return order(c, cursor) <= 0 })
	}
	return out[:min(l.Limit, len(out))], nil
}

// listed tells whether a channel is in the directory as l asks, as the
// PostgreSQL query decides: a channel the caller is in or another public
// one (not for a guest), of the type and the membership asked for.
func listed(l channels.DirectoryListing, c chat.Channel, joined bool) bool {
	visible := c.Kind != chat.KindDirect && (joined || c.Kind == chat.KindPublic && l.PublicReads)
	var typed bool
	switch l.Type {
	case channels.TypeArchived:
		typed = c.Archived()
	case channels.TypePublic, channels.TypePrivate:
		typed = !c.Archived() && string(c.Kind) == string(l.Type)
	default:
		typed = !c.Archived()
	}
	switch l.Show {
	case channels.ShowJoined:
		return visible && typed && joined
	case channels.ShowNotJoined:
		return visible && typed && !joined
	}
	return visible && typed
}

// directoryOrder compares listed channels in the order asked for, as the
// PostgreSQL store sorts them.
func directoryOrder(sort channels.DirectorySort) func(a, b channels.ListedChannel) int {
	return func(a, b channels.ListedChannel) int {
		switch sort {
		case channels.SortNewest:
			return b.ID.Compare(a.ID)
		case channels.SortByMembers:
			if a.Members != b.Members {
				return b.Members - a.Members
			}
		}
		return strings.Compare(a.Name, b.Name)
	}
}

// ReadableChannels implements chat.Store.
func (s *Store) ReadableChannels(_ context.Context, userID uuid.UUID, ids []uuid.UUID, publicReads bool) ([]chat.ChannelView, error) {
	defer s.lock()()
	var out []chat.ChannelView
	for _, id := range ids {
		c, ok := s.data.channels[id]
		m, member := s.data.members[[2]uuid.UUID{id, userID}]
		if ok && (member || c.Kind == chat.KindPublic && publicReads) {
			out = append(out, chat.ChannelView{Channel: c, Role: m.Role})
		}
	}
	return out, nil
}

// ChannelsOfUser implements chat.Store.
func (s *Store) ChannelsOfUser(_ context.Context, l channels.Memberships) ([]chat.ChannelView, error) {
	defer s.lock()()
	var out []chat.ChannelView
	for key, m := range s.data.members {
		if key[1] == l.User && key[0].Compare(l.After) > 0 && reaches(l.Reach, key[0]) && s.readsToo(l.ReadableBy, l.PublicReads, key[0]) {
			unread := s.unread(key)
			view := chat.ChannelView{
				Channel: s.data.channels[key[0]], Role: m.Role, Head: s.headOf(key), Unread: unread > 0,
				Mentions: s.mentionsAfterRead(key, false), Broadcasts: s.mentionsAfterRead(key, true),
				LastActivityAt: s.lastActivity(key[0]), HiddenAt: m.HiddenAt,
			}
			if view.Kind == chat.KindDirect {
				view.UnreadCount = unread
			}
			out = append(out, view)
		}
	}
	slices.SortFunc(out, func(a, b chat.ChannelView) int { return a.ID.Compare(b.ID) })
	return out[:min(l.Limit, len(out))], nil
}

func (s *Store) countMembers(channelID uuid.UUID) int {
	n := 0
	for key := range s.data.members {
		if key[0] == channelID {
			n++
		}
	}
	return n
}

// reaches is the store's reach filter: nil keeps every channel.
func reaches(reach []uuid.UUID, id uuid.UUID) bool { return reach == nil || slices.Contains(reach, id) }

// readsToo: no account given, or one that reads the channel (it is public
// or the account is a member). The caller holds the lock.
func (s *Store) readsToo(readableBy *uuid.UUID, publicReads bool, channelID uuid.UUID) bool {
	if readableBy == nil || publicReads && s.data.channels[channelID].Kind == chat.KindPublic {
		return true
	}
	_, member := s.data.members[[2]uuid.UUID{channelID, *readableBy}]
	return member
}

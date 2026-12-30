// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// InsertMessage implements chat.Store.
func (s *Store) InsertMessage(_ context.Context, m chat.Message) error {
	defer s.lock()()
	if _, taken := s.data.messages[m.ID]; taken {
		return chat.ErrConflict // the primary key
	}
	for _, other := range s.data.messages {
		if m.Relayed() && other.ChannelID == m.ChannelID && other.Origin.ID == m.Origin.ID {
			return chat.ErrConflict // messages_origin_id
		}
		if m.Answer.To != (uuid.UUID{}) && other.Answer.To == m.Answer.To && other.AuthorID == m.AuthorID {
			return chat.ErrAnsweredOnce
		}
	}
	s.data.messages[m.ID] = m
	return nil
}

// MessageByID implements chat.Store.
func (s *Store) MessageByID(_ context.Context, id uuid.UUID) (chat.Message, error) {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok {
		return chat.Message{}, chat.ErrNotFound
	}
	return m, nil
}

// MessagesByID implements chat.Store.
func (s *Store) MessagesByID(_ context.Context, ids []uuid.UUID) ([]chat.Message, error) {
	defer s.lock()()
	var out []chat.Message
	for _, id := range ids {
		if m, ok := s.data.messages[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// MessageForUpdate implements chat.Store; InTx already serializes.
func (s *Store) MessageForUpdate(ctx context.Context, id uuid.UUID) (chat.Message, error) {
	return s.MessageByID(ctx, id)
}

// MessagesOfChannel implements chat.Store.
func (s *Store) MessagesOfChannel(_ context.Context, channelID, before uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	return s.listed(read(within, inList(channelID)), limit, -1, before), nil
}

// MessagesOfChannelAfter implements chat.Store.
func (s *Store) MessagesOfChannelAfter(_ context.Context, channelID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	return s.listed(read(within, inList(channelID)), limit, 1, after), nil
}

// read is in for the messages within reads, all for nil.
func read(within *chat.ReadBounds, in func(chat.Message) bool) func(chat.Message) bool {
	return func(m chat.Message) bool { return in(m) && (within == nil || within.Reads(m)) }
}

// inList is whether a message shows in a channel's list: a reply only when
// it was also sent to the channel.
func inList(channelID uuid.UUID) func(chat.Message) bool {
	return func(m chat.Message) bool { return m.ChannelID == channelID && (!m.Reply() || m.AlsoInChannel) }
}

// listed lists the messages of a list (a channel's, a thread's) from the
// cursor on, away from it: older and newest first for side -1, newer and
// oldest first for side 1.
func (s *Store) listed(in func(chat.Message) bool, limit, side int, cursor uuid.UUID) []chat.Message {
	defer s.lock()()
	var out []chat.Message
	for _, m := range s.data.messages {
		if in(m) && m.ID.Compare(cursor) == side {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.Message) int { return side * a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))]
}

// MarkEdited implements chat.Store.
func (s *Store) MarkEdited(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	m := s.data.messages[id]
	m.EditedAt = &at
	s.data.messages[id] = m
	return nil
}

// MarkDeleted implements chat.Store.
func (s *Store) MarkDeleted(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	m := s.data.messages[id]
	m.DeletedAt = &at
	m.Answer.Steps = nil
	m.Cards, m.Command = nil, nil
	s.data.messages[id] = m
	return nil
}

// InsertVersion implements chat.Store; a taken number is a conflict, as
// the primary key makes it in PostgreSQL.
func (s *Store) InsertVersion(_ context.Context, v chat.Version) error {
	defer s.lock()()
	for _, old := range s.data.versions[v.MessageID] {
		if old.Number == v.Number {
			return chat.ErrConflict
		}
	}
	s.data.versions[v.MessageID] = append(s.data.versions[v.MessageID], v)
	return nil
}

// LatestVersions implements chat.Store.
func (s *Store) LatestVersions(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]chat.Version, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.Version{}
	for _, id := range ids {
		versions := s.data.versions[id]
		if s.data.messages[id].ChannelID == channelID && len(versions) > 0 {
			out[id] = versions[len(versions)-1]
		}
	}
	return out, nil
}

// VersionsOfMessage implements chat.Store.
func (s *Store) VersionsOfMessage(_ context.Context, id uuid.UUID) ([]chat.Version, error) {
	defer s.lock()()
	return slices.Clone(s.data.versions[id]), nil
}

// DeleteVersions implements chat.Store.
func (s *Store) DeleteVersions(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data.versions, id)
	return nil
}

// Accounts is a chat.Accounts that knows a fixed set of enabled ids.
type Accounts map[uuid.UUID]bool

// Addable implements chat.Accounts.
func (a Accounts) Addable(_ context.Context, ids []uuid.UUID) error {
	for _, id := range ids {
		if !a[id] {
			return chat.ErrNotFound
		}
	}
	return nil
}

// ActiveOf implements chat.Accounts.
func (a Accounts) ActiveOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if a[id] && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// Manages implements chat.Accounts: every known id is a person, so none.
func (a Accounts) Manages(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// Kinds implements chat.Accounts: every known id is a person.
func (a Accounts) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		if _, ok := a[id]; ok {
			out[id] = identity.KindPerson
		}
	}
	return out, nil
}

// Parties implements chat.Accounts: none of these is described, so each
// is what its kind says.
func (a Accounts) Parties(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Party, error) {
	return map[uuid.UUID]identity.Party{}, nil
}

// Guests implements chat.Accounts: none of these is a guest.
func (a Accounts) Guests(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// Directable implements chat.Accounts: as Addable.
func (a Accounts) Directable(ctx context.Context, ids []uuid.UUID) error { return a.Addable(ctx, ids) }

// ServiceAccountsOf implements chat.Accounts: nobody owns one.
func (a Accounts) ServiceAccountsOf(context.Context, []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	return nil, nil
}

// ServiceAccountOwner implements chat.Accounts: nobody owns one.
func (a Accounts) ServiceAccountOwner(context.Context, uuid.UUID) (uuid.UUID, error) {
	return uuid.UUID{}, nil
}

// PersonalServiceAccounts is Accounts with the service accounts of people
// in Owners (account to owner): only the owner adds one to a channel, and
// anyone opens a direct conversation with it.
type PersonalServiceAccounts struct {
	Accounts
	Owners map[uuid.UUID]uuid.UUID
}

// Addable implements chat.Accounts.
func (a PersonalServiceAccounts) Addable(ctx context.Context, ids []uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if owner, owned := a.Owners[id]; owned && owner != p.UserID {
			return chat.ErrNotFound
		}
	}
	return a.Accounts.Addable(ctx, ids)
}

// ServiceAccountOwner implements chat.Accounts.
func (a PersonalServiceAccounts) ServiceAccountOwner(_ context.Context, id uuid.UUID) (uuid.UUID, error) {
	return a.Owners[id], nil
}

// ServiceAccountsOf implements chat.Accounts.
func (a PersonalServiceAccounts) ServiceAccountsOf(_ context.Context, ownerIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	out := map[uuid.UUID][]uuid.UUID{}
	for id, owner := range a.Owners {
		if slices.Contains(ownerIDs, owner) {
			out[owner] = append(out[owner], id)
		}
	}
	return out, nil
}

// WithGuests is Accounts of which those in Of are guests.
type WithGuests struct {
	Accounts
	Of map[uuid.UUID]bool
}

// Guests implements chat.Accounts.
func (a WithGuests) Guests(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !a.Of[id] }), nil
}

// RepliesOf implements chat.Store.
func (s *Store) RepliesOf(_ context.Context, rootID, before uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	return s.listed(read(within, inThread(rootID)), limit, -1, before), nil
}

// RepliesOfAfter implements chat.Store.
func (s *Store) RepliesOfAfter(_ context.Context, rootID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error) {
	return s.listed(read(within, inThread(rootID)), limit, 1, after), nil
}

func inThread(rootID uuid.UUID) func(chat.Message) bool {
	return func(m chat.Message) bool { return m.ThreadRootID == rootID }
}

// Threads implements chat.Store.
func (s *Store) Threads(_ context.Context, rootIDs []uuid.UUID) (map[uuid.UUID]chat.Thread, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.Thread{}
	for _, m := range s.data.messages {
		if m.Reply() && !m.Deleted() && slices.Contains(rootIDs, m.ThreadRootID) {
			t := out[m.ThreadRootID]
			t.Replies++
			if m.CreatedAt.After(t.LastReplyAt) {
				t.LastReplyAt = m.CreatedAt
			}
			out[m.ThreadRootID] = t
		}
	}
	return out, nil
}

// MarkRead implements chat.Store.
func (s *Store) MarkRead(_ context.Context, channelID, userID, messageID uuid.UUID, at time.Time) error {
	defer s.lock()()
	key := [2]uuid.UUID{channelID, userID}
	if messageID.Compare(s.data.reads[key]) >= 0 {
		s.data.reads[key], s.data.readAt[key] = messageID, at
	}
	return nil
}

// unread counts as the PostgreSQL query does; the caller holds the lock.
func (s *Store) unread(key [2]uuid.UUID) int {
	n := 0
	for _, m := range s.data.messages {
		if m.ChannelID == key[0] && news(m, s.data.reads[key], s.data.readAt[key]) && m.AuthorID != key[1] &&
			!m.Deleted() && m.System == nil && (!m.Reply() || m.AlsoInChannel) {
			n++
		}
	}
	return min(n, chat.MaxUnread)
}

// ReadPosition is a member's read position, for tests.
func (s *Store) ReadPosition(channelID, userID uuid.UUID) uuid.UUID {
	defer s.lock()()
	return s.data.reads[[2]uuid.UUID{channelID, userID}]
}

// lastActivity is when the newest message shown in the channel was
// posted, its creation before the first.
func (s *Store) lastActivity(channelID uuid.UUID) time.Time {
	at := s.data.channels[channelID].CreatedAt
	var newest uuid.UUID
	for _, m := range s.data.messages {
		if m.ChannelID == channelID && m.System == nil && (!m.Reply() || m.AlsoInChannel) && m.ID.Compare(newest) > 0 {
			newest, at = m.ID, m.CreatedAt
		}
	}
	return at
}

// ThreadParticipants implements chat.Store.
func (s *Store) ThreadParticipants(_ context.Context, rootID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	add := func(channelID, userID uuid.UUID) {
		_, member := s.data.members[[2]uuid.UUID{channelID, userID}]
		if member && !slices.Contains(out, userID) {
			out = append(out, userID)
		}
	}
	for _, m := range s.data.messages {
		if (m.ID == rootID || m.ThreadRootID == rootID) && !s.unfollowedBy(rootID, m.AuthorID) {
			add(m.ChannelID, m.AuthorID)
		}
	}
	for key, t := range s.data.threadReads {
		if key[0] == rootID && !t.unfollowed {
			add(s.data.messages[rootID].ChannelID, key[1])
		}
	}
	return out, nil
}

// SetReadPosition implements chat.Store.
func (s *Store) SetReadPosition(_ context.Context, channelID, userID, messageID uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data.members[[2]uuid.UUID{channelID, userID}]; ok {
		s.data.reads[[2]uuid.UUID{channelID, userID}] = messageID
	}
	return nil
}

// HideConversation implements chat.Store.
func (s *Store) HideConversation(_ context.Context, channelID, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	m, ok := s.data.members[[2]uuid.UUID{channelID, userID}]
	if !ok {
		return chat.ErrNotFound
	}
	m.HiddenAt = &at
	s.data.members[[2]uuid.UUID{channelID, userID}] = m
	return nil
}

// ShowConversation implements chat.Store.
func (s *Store) ShowConversation(_ context.Context, channelID, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	m, ok := s.data.members[[2]uuid.UUID{channelID, userID}]
	if !ok || m.HiddenAt == nil {
		return false, nil
	}
	m.HiddenAt = nil
	s.data.members[[2]uuid.UUID{channelID, userID}] = m
	return true, nil
}

// unfollowedBy reports whether the person unfollowed the thread, as
// ThreadParticipants counts it: a row only reading made is no unfollow.
func (s *Store) unfollowedBy(rootID, userID uuid.UUID) bool {
	t := s.data.threadReads[[2]uuid.UUID{rootID, userID}]
	return t.unfollowed && !t.onlyRead
}

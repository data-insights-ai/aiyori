// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
)

// InsertReaction implements chat.Store.
func (s *Store) InsertReaction(_ context.Context, r chat.Reaction) (bool, error) {
	defer s.lock()()
	if slices.ContainsFunc(s.data.reactions, same(r.MessageID, r.Emoji, r.UserID)) {
		return false, nil
	}
	s.data.reactions = append(s.data.reactions, r)
	return true, nil
}

// DeleteReaction implements chat.Store.
func (s *Store) DeleteReaction(_ context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	n := len(s.data.reactions)
	s.data.reactions = slices.DeleteFunc(s.data.reactions, same(messageID, emoji, userID))
	return len(s.data.reactions) < n, nil
}

// DeleteReactionsOfMessage implements chat.Store.
func (s *Store) DeleteReactionsOfMessage(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	s.data.reactions = slices.DeleteFunc(s.data.reactions, func(r chat.Reaction) bool { return r.MessageID == messageID })
	return nil
}

// ReactionsOf implements chat.Store.
func (s *Store) ReactionsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Reaction, error) {
	defer s.lock()()
	return byMessage(s.data.reactions, ids, func(r chat.Reaction) (uuid.UUID, time.Time, uuid.UUID) { return r.MessageID, r.CreatedAt, r.UserID }), nil
}

// ReactionEmoji implements chat.Store.
func (s *Store) ReactionEmoji(_ context.Context, messageID uuid.UUID) ([]string, error) {
	defer s.lock()()
	var out []string
	for _, r := range s.data.reactions {
		if r.MessageID == messageID && !slices.Contains(out, r.Emoji) {
			out = append(out, r.Emoji)
		}
	}
	return out, nil
}

func same(messageID uuid.UUID, emoji string, userID uuid.UUID) func(chat.Reaction) bool {
	return func(r chat.Reaction) bool { return r.MessageID == messageID && r.Emoji == emoji && r.UserID == userID }
}

// threadRead is a person's read position in a thread, zero for none,
// whether they unfollowed it, and whether only reading made the row
// (onlyRead), which following treats as none.
type threadRead struct {
	read       uuid.UUID
	at         time.Time // when they last marked it
	unfollowed bool
	onlyRead   bool
}

// FollowThread implements chat.Store.
func (s *Store) FollowThread(_ context.Context, rootID, userID, readID uuid.UUID, refollow bool) error {
	defer s.lock()()
	key := [2]uuid.UUID{rootID, userID}
	t := s.data.threadReads[key]
	t.read = maxID(t.read, readID)
	t.unfollowed = t.unfollowed && !refollow && !t.onlyRead
	t.onlyRead = false
	s.data.threadReads[key] = t
	return nil
}

// FollowMentioned implements chat.Store.
func (s *Store) FollowMentioned(ctx context.Context, rootID, userID uuid.UUID) error {
	return s.FollowThread(ctx, rootID, userID, uuid.UUID{}, true)
}

// SetThreadFollowing implements reading.Store.
func (s *Store) SetThreadFollowing(_ context.Context, rootID, userID uuid.UUID, following bool) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{rootID, userID}
	t, ok := s.data.threadReads[key]
	if ok && t.unfollowed != following && !t.onlyRead {
		return false, nil
	}
	if !ok {
		for _, m := range s.data.messages {
			if m.ThreadRootID == rootID {
				t.read = maxID(t.read, m.ID)
			}
		}
	}
	t.unfollowed, t.onlyRead = !following, false
	s.data.threadReads[key] = t
	return true, nil
}

// FollowsAmong implements chat.Store.
func (s *Store) FollowsAmong(_ context.Context, userID uuid.UUID, rootIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	defer s.lock()()
	out := map[uuid.UUID]bool{}
	for _, id := range rootIDs {
		if t, ok := s.data.threadReads[[2]uuid.UUID{id, userID}]; ok {
			out[id] = !t.unfollowed
		}
	}
	return out, nil
}

// MarkThreadRead implements chat.Store.
func (s *Store) MarkThreadRead(_ context.Context, rootID, userID, readID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{rootID, userID}
	t, ok := s.data.threadReads[key]
	if ok && readID.Compare(t.read) < 0 {
		return false, nil
	}
	if !ok {
		t.unfollowed = !s.wroteIn(rootID, userID)
		t.onlyRead = t.unfollowed
	}
	t.read, t.at = readID, at
	s.data.threadReads[key] = t
	return true, nil
}

// ThreadsOfUser implements chat.Store, as the PostgreSQL query does.
func (s *Store) ThreadsOfUser(_ context.Context, q reading.ThreadsQuery) ([]reading.FollowedThread, error) {
	defer s.lock()()
	var out []reading.FollowedThread
	for key, read := range s.data.threadReads {
		if key[1] != q.UserID || read.unfollowed {
			continue
		}
		t, ok := s.followed(key[0], q.UserID, read, q.PublicReads)
		if ok && listsThread(q, key[0], t) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b reading.FollowedThread) int { return b.LastReplyID.Compare(a.LastReplyID) })
	return out[:min(q.Limit, len(out))], nil
}

// listsThread says whether the query lists the followed thread of root:
// in its reach and its roots, before its cursor, and unread if it asks.
func listsThread(q reading.ThreadsQuery, root uuid.UUID, t reading.FollowedThread) bool {
	return reaches(q.Reach, t.Root.ChannelID) && (q.Roots == nil || slices.Contains(q.Roots, root)) &&
		t.LastReplyID.Compare(q.Before) < 0 && (!q.UnreadOnly || t.Unread > 0)
}

// followed sums up a thread for a follower who may read its channel; the
// caller holds the lock.
func (s *Store) followed(rootID, userID uuid.UUID, read threadRead, publicReads bool) (reading.FollowedThread, bool) {
	root := s.data.messages[rootID]
	_, member := s.data.members[[2]uuid.UUID{root.ChannelID, userID}]
	if !member && (!publicReads || s.data.channels[root.ChannelID].Kind != chat.KindPublic) {
		return reading.FollowedThread{}, false
	}
	t := reading.FollowedThread{Root: root, Seq: s.data.log.threads[rootID].seq}
	for _, m := range s.data.messages {
		if m.ThreadRootID != rootID {
			continue
		}
		t.LastReplyID = maxID(t.LastReplyID, m.ID)
		if !m.Deleted() && m.CreatedAt.After(t.LastReplyAt) {
			t.LastReplyAt = m.CreatedAt
		}
		if m.AuthorID != userID && !m.Deleted() && news(m, read.read, read.at) {
			t.Unread++
		}
	}
	t.Unread = min(t.Unread, chat.MaxUnread)
	return t, t.LastReplyID != (uuid.UUID{})
}

func maxID(a, b uuid.UUID) uuid.UUID {
	if a.Compare(b) >= 0 {
		return a
	}
	return b
}

// ThreadReadPosition is a person's read position in a thread and whether
// they follow it, for tests.
func (s *Store) ThreadReadPosition(rootID, userID uuid.UUID) (uuid.UUID, bool) {
	defer s.lock()()
	t, ok := s.data.threadReads[[2]uuid.UUID{rootID, userID}]
	return t.read, ok && !t.unfollowed
}

// SetThreadRead implements chat.Store.
func (s *Store) SetThreadRead(_ context.Context, rootID, userID, readID uuid.UUID) error {
	defer s.lock()()
	s.data.threadReads[[2]uuid.UUID{rootID, userID}] = threadRead{read: readID}
	return nil
}

// InsertAcknowledgement implements acknowledging.Store.
func (s *Store) InsertAcknowledgement(_ context.Context, a chat.Acknowledgement) (bool, error) {
	defer s.lock()()
	if slices.ContainsFunc(s.data.acks, acked(a.MessageID, a.UserID)) {
		return false, nil
	}
	s.data.acks = append(s.data.acks, a)
	return true, nil
}

// DeleteAcknowledgement implements acknowledging.Store.
func (s *Store) DeleteAcknowledgement(_ context.Context, messageID, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	n := len(s.data.acks)
	s.data.acks = slices.DeleteFunc(s.data.acks, acked(messageID, userID))
	return len(s.data.acks) < n, nil
}

// DeleteAcknowledgementsOfMessage implements chat.Store.
func (s *Store) DeleteAcknowledgementsOfMessage(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	s.data.acks = slices.DeleteFunc(s.data.acks, func(a chat.Acknowledgement) bool { return a.MessageID == messageID })
	return nil
}

// AcknowledgementsOf implements chat.Store.
func (s *Store) AcknowledgementsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Acknowledgement, error) {
	defer s.lock()()
	return byMessage(s.data.acks, ids, func(a chat.Acknowledgement) (uuid.UUID, time.Time, uuid.UUID) { return a.MessageID, a.At, a.UserID }), nil
}

func acked(messageID, userID uuid.UUID) func(chat.Acknowledgement) bool {
	return func(a chat.Acknowledgement) bool { return a.MessageID == messageID && a.UserID == userID }
}

// byMessage groups those of items on a message of ids by message, each
// oldest first and then by person, as the postgres store lists reactions
// and acknowledgements. key reads an item's message, time and person.
func byMessage[T any](items []T, ids []uuid.UUID, key func(T) (uuid.UUID, time.Time, uuid.UUID)) map[uuid.UUID][]T {
	out := map[uuid.UUID][]T{}
	for _, item := range items {
		if message, _, _ := key(item); slices.Contains(ids, message) {
			out[message] = append(out[message], item)
		}
	}
	for _, list := range out {
		slices.SortStableFunc(list, func(a, b T) int {
			_, aAt, aUser := key(a)
			_, bAt, bUser := key(b)
			return cmp.Or(aAt.Compare(bAt), aUser.Compare(bUser))
		})
	}
	return out
}

// WithholdReaction implements reactions.Store.
func (s *Store) WithholdReaction(_ context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	i := slices.IndexFunc(s.data.reactions, same(messageID, emoji, userID))
	if i < 0 {
		return false, nil
	}
	r := s.data.reactions[i]
	r.WithdrawnAt = at
	s.data.kept.reactions = append(s.data.kept.reactions, r)
	s.data.reactions = slices.Delete(s.data.reactions, i, i+1)
	return true, nil
}

// WithholdAcknowledgement implements acknowledging.Store.
func (s *Store) WithholdAcknowledgement(_ context.Context, messageID, userID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	i := slices.IndexFunc(s.data.acks, acked(messageID, userID))
	if i < 0 {
		return false, nil
	}
	a := s.data.acks[i]
	a.WithdrawnAt = at
	s.data.kept.acks = append(s.data.kept.acks, a)
	s.data.acks = slices.Delete(s.data.acks, i, i+1)
	return true, nil
}

// wroteIn reports whether the person wrote the thread's first message or
// a reply in it, as the PostgreSQL MarkThreadRead decides.
func (s *Store) wroteIn(rootID, userID uuid.UUID) bool {
	for _, m := range s.data.messages {
		if (m.ID == rootID || m.ThreadRootID == rootID) && m.AuthorID == userID {
			return true
		}
	}
	return false
}

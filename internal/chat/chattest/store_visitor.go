// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// concerns says whether m goes with the visitor: its own message, an answer
// to it, or one that shows a command it typed.
func concerns(m chat.Message, visitorID uuid.UUID) bool {
	return m.AuthorID == visitorID || m.Answer.For == visitorID || m.Command != nil && m.Command.UserID == visitorID
}

// VisitorMessages implements chat.Store.
func (s *Store) VisitorMessages(_ context.Context, visitorID uuid.UUID, held chat.Held, after uuid.UUID, limit int) ([]records.ExpiredRoot, error) {
	defer s.lock()()
	var out []records.ExpiredRoot
	for _, m := range s.data.messages {
		if concerns(m, visitorID) && m.ID.Compare(after) > 0 && !s.threadHeld(m.ID, held) {
			out = append(out, records.ExpiredRoot{ID: m.ID, ChannelID: m.ChannelID})
		}
	}
	slices.SortFunc(out, func(a, b records.ExpiredRoot) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// DeleteReactionsBy implements chat.Store.
func (s *Store) DeleteReactionsBy(_ context.Context, userID uuid.UUID, held chat.Held) error {
	defer s.lock()()
	eraseMarks(s, &s.data.reactions, &s.data.kept.reactions, userID, held, func(r chat.Reaction) (uuid.UUID, uuid.UUID) { return r.UserID, r.MessageID })
	return nil
}

// DeleteAcknowledgementsBy implements records.VisitorStore.
func (s *Store) DeleteAcknowledgementsBy(_ context.Context, userID uuid.UUID, held chat.Held) error {
	defer s.lock()()
	eraseMarks(s, &s.data.acks, &s.data.kept.acks, userID, held, func(a chat.Acknowledgement) (uuid.UUID, uuid.UUID) { return a.UserID, a.MessageID })
	return nil
}

// eraseMarks deletes the person's marks of live, those on messages held
// moved into kept first; the caller holds the lock.
func eraseMarks[T any](s *Store, live, kept *[]T, userID uuid.UUID, held chat.Held, of func(T) (user, message uuid.UUID)) {
	keepApart(live, kept, func(x T) bool {
		user, message := of(x)
		return user == userID && s.covers(s.data.messages[message], held)
	})
	*live = slices.DeleteFunc(*live, func(x T) bool { user, _ := of(x); return user == userID })
}

// ReleaseUploadsBy implements chat.Store.
func (s *Store) ReleaseUploadsBy(_ context.Context, uploaderID uuid.UUID, at time.Time) error {
	defer s.lock()()
	for id, a := range s.data.files {
		if a.UploaderID == uploaderID && a.DeletedAt == nil && a.MessageID == (uuid.UUID{}) {
			a.DeletedAt = &at
			s.data.files[id] = a
		}
	}
	return nil
}

// ChannelsCreatedBy implements chat.Store.
func (s *Store) ChannelsCreatedBy(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, c := range s.data.channels {
		if c.CreatedBy == userID && c.Kind != chat.KindDirect {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// ForgetMember implements chat.Store.
func (s *Store) ForgetMember(_ context.Context, userID uuid.UUID, _ chat.Held) ([]uuid.UUID, error) {
	defer s.lock()()
	var left []uuid.UUID
	for key, m := range s.data.members {
		if m.UserID == userID {
			left = append(left, m.ChannelID)
			delete(s.data.members, key)
		}
	}
	delete(s.data.sidebars, userID)
	slices.SortFunc(left, uuid.UUID.Compare)
	return left, nil
}

// VisitorTrace implements chat.Store.
func (s *Store) VisitorTrace(_ context.Context, visitorID uuid.UUID, held chat.Held) ([]records.ExpiredRoot, error) {
	defer s.lock()()
	by := func(m chat.Message) bool { return concerns(m, visitorID) }
	var out []records.ExpiredRoot
	for _, m := range s.data.messages {
		root, ok := s.data.messages[m.ThreadRootID]
		unit := m.ID // what the erasure deletes it with
		if !by(m) {
			unit = root.ID
		}
		if (by(m) || ok && by(root)) && !s.threadHeld(unit, held) {
			out = append(out, records.ExpiredRoot{ID: m.ID, ChannelID: m.ChannelID})
		}
	}
	slices.SortFunc(out, func(a, b records.ExpiredRoot) int { return a.ID.Compare(b.ID) })
	return out, nil
}

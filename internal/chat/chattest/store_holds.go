// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

// Legal holds on the fake (docs/explanation/legal-holds.md).

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// heldMessage is a deleted message a hold keeps: who deleted it, when,
// and its versions.
type heldMessage struct {
	deletion records.Deletion
	versions []chat.Version
}

// kept is what legal holds keep apart: reactions and acknowledgements
// taken back from held messages (WithdrawnAt), and those and the answers
// of deleted held messages.
type kept struct {
	reactions []chat.Reaction
	acks      []chat.Acknowledgement
	answers   []chat.InteractionAnswer
	ballots   []chat.SealedBallot
}

// covers is chat.Held.Covers on the fake's data; the caller holds the lock.
func (s *Store) covers(m chat.Message, held chat.Held) bool {
	c := s.data.channels[m.ChannelID]
	var members []uuid.UUID
	for key := range s.data.members {
		if key[0] == m.ChannelID {
			members = append(members, key[1])
		}
	}
	return held.Covers(m, c, members)
}

// threadHeld reports whether held covers the root or a reply of its thread.
func (s *Store) threadHeld(rootID uuid.UUID, held chat.Held) bool {
	for _, m := range s.data.messages {
		if (m.ID == rootID || m.ThreadRootID == rootID) && s.covers(m, held) {
			return true
		}
	}
	return false
}

// LockHolds implements chat.Store; InTx already serializes.
func (s *Store) LockHolds(context.Context) error { return nil }

// Covered implements chat.Store.
func (s *Store) Covered(_ context.Context, messageID uuid.UUID, held chat.Held) (bool, error) {
	defer s.lock()()
	m, ok := s.data.messages[messageID]
	if !ok {
		return false, chat.ErrNotFound
	}
	return s.covers(m, held), nil
}

// KeepDeleted implements chat.Store.
func (s *Store) KeepDeleted(_ context.Context, messageID, by uuid.UUID, at time.Time) error {
	defer s.lock()()
	if _, ok := s.data.held[messageID]; !ok {
		deletion := records.Deletion{By: by, At: at, Cards: s.data.messages[messageID].Cards, Command: s.data.messages[messageID].Command}
		s.data.held[messageID] = heldMessage{deletion: deletion, versions: slices.Clone(s.data.versions[messageID])}
	}
	// Its reactions, acknowledgements and answers leave the chat for the hold.
	keepApart(&s.data.reactions, &s.data.kept.reactions, func(r chat.Reaction) bool { return r.MessageID == messageID })
	keepApart(&s.data.acks, &s.data.kept.acks, func(a chat.Acknowledgement) bool { return a.MessageID == messageID })
	keepApart(&s.data.answers, &s.data.kept.answers, func(a chat.InteractionAnswer) bool { return a.MessageID == messageID })
	keepBallots(&s.data.ballots, &s.data.kept.ballots, func(b chat.SealedBallot) bool { return b.MessageID == messageID })
	// No hold keeps an anonymous choice: the poll is sealed.
	s.seal(messageID)
	return nil
}

// ReleaseUnheld implements chat.Store.
func (s *Store) ReleaseUnheld(_ context.Context, held chat.Held) (int, error) {
	defer s.lock()()
	unheld := func(id uuid.UUID) bool {
		m, ok := s.data.messages[id]
		return !ok || !s.covers(m, held)
	}
	s.data.kept.reactions = slices.DeleteFunc(s.data.kept.reactions, func(r chat.Reaction) bool { return unheld(r.MessageID) })
	s.data.kept.acks = slices.DeleteFunc(s.data.kept.acks, func(a chat.Acknowledgement) bool { return unheld(a.MessageID) })
	s.data.kept.answers = slices.DeleteFunc(s.data.kept.answers, func(a chat.InteractionAnswer) bool { return unheld(a.MessageID) })
	s.data.kept.ballots = slices.DeleteFunc(s.data.kept.ballots, func(b chat.SealedBallot) bool { return unheld(b.MessageID) })
	n := 0
	for id := range s.data.held {
		if !unheld(id) {
			continue
		}
		delete(s.data.held, id)
		delete(s.data.interactions, id)
		delete(s.data.sealedPolls, id)
		delete(s.data.blind.boxes, id)
		n++
	}
	return n, nil
}

// HeldPartsOf implements chat.Store.
func (s *Store) HeldPartsOf(_ context.Context, ids []uuid.UUID) (records.HeldParts, error) {
	defer s.lock()()
	return records.HeldParts{
		Reactions: byMessage(s.data.kept.reactions, ids,
			func(r chat.Reaction) (uuid.UUID, time.Time, uuid.UUID) { return r.MessageID, r.CreatedAt, r.UserID }),
		Acknowledgements: byMessage(s.data.kept.acks, ids, func(a chat.Acknowledgement) (uuid.UUID, time.Time, uuid.UUID) { return a.MessageID, a.At, a.UserID }),
		Answers:          byMessage(s.data.kept.answers, ids, answerKey),
		Ballots:          byMessage(s.data.kept.ballots, ids, ballotKey),
	}, nil
}

// AnswersOfMessages implements chat.Store.
func (s *Store) AnswersOfMessages(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.InteractionAnswer, error) {
	defer s.lock()()
	return byMessage(s.data.answers, ids, answerKey), nil
}

func answerKey(a chat.InteractionAnswer) (uuid.UUID, time.Time, uuid.UUID) {
	return a.MessageID, a.AnsweredAt, a.UserID
}

// keepApart moves the items of live that match into kept: a hold keeps
// them apart from the chat. The caller holds the lock.
func keepApart[T any](live, kept *[]T, match func(T) bool) {
	for _, item := range *live {
		if match(item) {
			*kept = append(*kept, item)
		}
	}
	*live = slices.DeleteFunc(*live, match)
}

// HeldMessagesAfter implements chat.Store.
func (s *Store) HeldMessagesAfter(_ context.Context, hold chat.Hold, channelID, after uuid.UUID, limit int) ([]chat.Message, error) {
	defer s.lock()()
	var out []chat.Message
	for _, m := range s.data.messages {
		if m.ID.Compare(after) > 0 && (channelID == (uuid.UUID{}) || m.ChannelID == channelID) && s.covers(m, chat.Held{hold}) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.Message) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// VersionsOfMessages implements chat.Store.
func (s *Store) VersionsOfMessages(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Version, error) {
	defer s.lock()()
	out := map[uuid.UUID][]chat.Version{}
	for _, id := range ids {
		if v := append(slices.Clone(s.data.versions[id]), s.data.held[id].versions...); len(v) > 0 {
			out[id] = v
		}
	}
	return out, nil
}

// HeldDeletions implements chat.Store.
func (s *Store) HeldDeletions(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]records.Deletion, error) {
	defer s.lock()()
	out := map[uuid.UUID]records.Deletion{}
	for _, id := range ids {
		if h, ok := s.data.held[id]; ok {
			out[id] = h.deletion
		}
	}
	return out, nil
}

// HeldAttachmentsOf implements chat.Store.
func (s *Store) HeldAttachmentsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Attachment, error) {
	defer s.lock()()
	out := map[uuid.UUID][]chat.Attachment{}
	for _, a := range s.data.files {
		_, kept := s.data.held[a.MessageID]
		if a.Attached() && slices.Contains(ids, a.MessageID) && (a.DeletedAt == nil || kept) {
			out[a.MessageID] = append(out[a.MessageID], a)
		}
	}
	for id := range out {
		slices.SortFunc(out[id], func(x, y chat.Attachment) int { return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), x.ID.Compare(y.ID)) })
	}
	return out, nil
}

// HeldCountsBy implements chat.Store.
func (s *Store) HeldCountsBy(_ context.Context, person uuid.UUID, held chat.Held) (records.HeldCounts, error) {
	defer s.lock()()
	var out records.HeldCounts
	for _, m := range s.data.messages {
		if m.AuthorID == person && s.covers(m, held) {
			out.Messages++
		}
	}
	for _, a := range s.data.files {
		if m, ok := s.data.messages[a.MessageID]; ok && a.UploaderID == person && s.covers(m, held) {
			out.Files++
		}
	}
	for _, r := range slices.Concat(s.data.reactions, s.data.kept.reactions) {
		if m, ok := s.data.messages[r.MessageID]; ok && r.UserID == person && s.covers(m, held) {
			out.Reactions++
		}
	}
	return out, nil
}

// HeldAmong implements chat.Store.
func (s *Store) HeldAmong(_ context.Context, ids []uuid.UUID, held chat.Held) ([]uuid.UUID, error) {
	defer s.lock()()
	out := []uuid.UUID{}
	for _, id := range ids {
		if m, ok := s.data.messages[id]; ok && s.covers(m, held) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// HeldThreads implements chat.Store.
func (s *Store) HeldThreads(_ context.Context, roots []uuid.UUID, held chat.Held) ([]uuid.UUID, error) {
	defer s.lock()()
	return slices.DeleteFunc(slices.Clone(roots), func(id uuid.UUID) bool { return !s.threadHeld(id, held) }), nil
}

// ChannelsNamed implements chat.Store.
func (s *Store) ChannelsNamed(_ context.Context, text string, limit int) ([]chat.Channel, error) {
	defer s.lock()()
	var out []chat.Channel
	for _, c := range s.data.channels {
		if c.Kind != chat.KindDirect && strings.HasPrefix(strings.ToLower(c.Name), strings.ToLower(text)) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return cmp.Or(strings.Compare(a.Name, b.Name), a.ID.Compare(b.ID)) })
	return out[:min(limit, len(out))], nil
}

// HeldChannels implements chat.Store.
func (s *Store) HeldChannels(_ context.Context, h chat.Hold) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, m := range s.data.messages {
		if !slices.Contains(out, m.ChannelID) && s.covers(m, chat.Held{h}) {
			out = append(out, m.ChannelID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// ChannelsByIDs implements chat.Store.
func (s *Store) ChannelsByIDs(_ context.Context, ids []uuid.UUID) ([]chat.Channel, error) {
	defer s.lock()()
	out := []chat.Channel{}
	for _, id := range ids {
		if c, ok := s.data.channels[id]; ok {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b chat.Channel) int { return a.ID.Compare(b.ID) })
	return out, nil
}

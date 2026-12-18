// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// PersonalData implements chat.Store.
func (s *Store) PersonalData(_ context.Context, userID uuid.UUID) (records.PersonalData, error) {
	defer s.lock()()
	var out records.PersonalData
	for _, m := range s.data.members {
		if m.UserID == userID {
			out.Memberships = append(out.Memberships, m)
		}
	}
	slices.SortFunc(out.Memberships, func(a, b chat.Member) int { return a.JoinedAt.Compare(b.JoinedAt) })
	out.Through, out.HandRemovals = s.wayIn(userID)
	out.Posting = s.postingOf(userID)
	if st, ok := s.data.statuses[userID]; ok {
		out.Status = &st
	}
	for _, v := range s.data.saved {
		if v.UserID == userID {
			out.Saved = append(out.Saved, records.MessageMark{MessageID: v.Message.ID, ChannelID: v.Message.ChannelID, At: v.SavedAt})
		}
	}
	for _, p := range s.data.pins {
		if p.PinnedBy == userID {
			out.Pins = append(out.Pins, records.MessageMark{MessageID: p.Message.ID, ChannelID: p.Message.ChannelID, At: p.PinnedAt})
		}
	}
	out.Acknowledged, out.Answers = s.marksOf(userID)
	out.Voted = s.votedBy(userID)
	for _, b := range s.data.ballots {
		if m := s.data.messages[b.MessageID]; b.UserID == userID && !m.Deleted() {
			out.Ballots = append(out.Ballots, records.Ballot{SealedBallot: b, ChannelID: m.ChannelID})
		}
	}
	for _, f := range s.data.files {
		if f.UploaderID == userID && f.DeletedAt == nil {
			out.Files = append(out.Files, f)
		}
	}
	byID := func(a, b records.MessageMark) int { return a.MessageID.Compare(b.MessageID) }
	slices.SortFunc(out.Saved, byID)
	slices.SortFunc(out.Pins, byID)
	slices.SortFunc(out.Files, func(a, b chat.Attachment) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// marksOf are a person's acknowledgements and answers on messages that
// are not deleted, as the postgres store exports them; the caller holds
// the lock.
func (s *Store) marksOf(userID uuid.UUID) ([]records.MessageMark, []chat.InteractionAnswer) {
	var acks []records.MessageMark
	var answers []chat.InteractionAnswer
	for _, a := range s.data.acks {
		if m := s.data.messages[a.MessageID]; a.UserID == userID && !m.Deleted() {
			acks = append(acks, records.MessageMark{MessageID: a.MessageID, ChannelID: m.ChannelID, At: a.At})
		}
	}
	for _, a := range s.data.answers {
		if a.UserID == userID && !s.data.messages[a.MessageID].Deleted() {
			answers = append(answers, a)
		}
	}
	return acks, answers
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// PersonalData implements chat.Store.
func (s *Store) PersonalData(ctx context.Context, userID uuid.UUID) (records.PersonalData, error) {
	var out records.PersonalData
	members, err := s.q(ctx).MembershipsOfUser(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, m := range members {
		out.Memberships = append(out.Memberships, chat.Member{ChannelID: m.ChannelID, UserID: userID, Role: chat.Role(m.Role), JoinedAt: m.JoinedAt})
	}
	if out.Through, out.HandRemovals, err = s.wayIn(ctx, userID); err != nil {
		return out, err
	}
	statuses, err := s.q(ctx).StatusOfUser(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, r := range statuses {
		out.Status = &presence.Status{UserID: r.UserID, Emoji: r.Emoji, Text: r.Text, Until: r.ExpiresAt, UpdatedAt: r.UpdatedAt}
	}
	saves, err := s.q(ctx).SavesOfUser(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, r := range saves {
		out.Saved = append(out.Saved, records.MessageMark{MessageID: r.MessageID, ChannelID: r.ChannelID, At: r.SavedAt})
	}
	pins, err := s.q(ctx).PinsByUser(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, r := range pins {
		out.Pins = append(out.Pins, records.MessageMark{MessageID: r.MessageID, ChannelID: r.ChannelID, At: r.PinnedAt})
	}
	files, err := s.q(ctx).FilesOfUploader(ctx, userID)
	if err != nil {
		return out, err
	}
	out.Files = schema.Attachments(files)
	if out.Acknowledged, err = s.acknowledgementsOfUser(ctx, userID); err != nil {
		return out, err
	}
	posting, err := s.q(ctx).PosterChannelsOf(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, r := range posting {
		out.Posting = append(out.Posting, records.PosterMark{ChannelID: r.ChannelID, Since: r.AddedAt})
	}
	return out, s.choicesOf(ctx, userID, &out)
}

// choicesOf adds the person's answers, the anonymous polls they voted on
// and their ballots on sealed polls to out.
func (s *Store) choicesOf(ctx context.Context, userID uuid.UUID, out *records.PersonalData) error {
	var err error
	if out.Answers, out.Voted, err = s.votesOf(ctx, userID); err != nil {
		return err
	}
	ballots, err := s.q(ctx).SealedBallotsByUser(ctx, userID)
	for _, r := range ballots {
		out.Ballots = append(out.Ballots, records.Ballot{
			MessageID: r.MessageID, UserID: userID, Ciphertext: r.Ciphertext, CastAt: r.CastAt, ChannelID: r.ChannelID,
		})
	}
	return err
}

// votesOf lists the person's answers to buttons and forms, and the
// anonymous polls they voted on, which keep no answer.
func (s *Store) votesOf(ctx context.Context, userID uuid.UUID) ([]chat.InteractionAnswer, []records.PollVote, error) {
	rows, err := s.q(ctx).AnswersByUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	answers, err := schema.InteractionAnswers(rows)
	if err != nil {
		return nil, nil, err
	}
	voted, err := s.q(ctx).PollsVotedBy(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	var polls []records.PollVote
	for _, r := range voted {
		polls = append(polls, records.PollVote{MessageID: r.MessageID, ChannelID: r.ChannelID})
	}
	tokens, err := s.q(ctx).BallotTokensByUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range tokens {
		polls = append(polls, records.PollVote{MessageID: r.MessageID, ChannelID: r.ChannelID})
	}
	open, err := s.openVotesOf(ctx, userID)
	polls = append(polls, open...)
	slices.SortFunc(polls, func(a, b records.PollVote) int { return a.MessageID.Compare(b.MessageID) })
	return answers, polls, err
}

// openVotesOf lists the open anonymous polls userID voted on, found by
// their key on each.
func (s *Store) openVotesOf(ctx context.Context, userID uuid.UUID) ([]records.PollVote, error) {
	rows, err := s.q(ctx).OpenPollsWithVotes(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	polls, channels := make([]SealedPoll, len(rows)), map[uuid.UUID]uuid.UUID{}
	for i, r := range rows {
		polls[i], channels[r.MessageID] = SealedPoll{MessageID: r.MessageID, Secret: r.Secret}, r.ChannelID
	}
	marked, err := s.MarkedBy(ctx, userID, polls)
	var out []records.PollVote
	for _, id := range marked {
		out = append(out, records.PollVote{MessageID: id, ChannelID: channels[id]})
	}
	return out, err
}

// wayIn is the linked groups the person's memberships came through and
// the channels they were taken out of by hand.
func (s *Store) wayIn(ctx context.Context, userID uuid.UUID) (map[uuid.UUID][]uuid.UUID, []records.HandRemoval, error) {
	rows, err := s.q(ctx).MemberGroupsOfUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	through := map[uuid.UUID][]uuid.UUID{}
	for _, r := range rows {
		through[r.ChannelID] = append(through[r.ChannelID], r.GroupID)
	}
	removals, err := s.q(ctx).HandRemovalsOf(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	out := make([]records.HandRemoval, len(removals))
	for i, r := range removals {
		out[i] = records.HandRemoval{ChannelID: r.ChannelID, At: r.RemovedAt}
	}
	return through, out, nil
}

// acknowledgementsOfUser are a person's acknowledgements, for their
// export (PersonalData).
func (s *Store) acknowledgementsOfUser(ctx context.Context, userID uuid.UUID) ([]records.MessageMark, error) {
	rows, err := s.q(ctx).AcknowledgementsOfUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]records.MessageMark, len(rows))
	for i, r := range rows {
		out[i] = records.MessageMark{MessageID: r.MessageID, ChannelID: r.ChannelID, At: r.CreatedAt}
	}
	return out, nil
}

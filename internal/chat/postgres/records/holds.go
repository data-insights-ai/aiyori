// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// The bounds an open end of a hold stands for in chat.held, whose rows
// compare created_at against both.
var (
	openFrom = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	openTo   = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
)

// held is the holds flattened for chat.held: one row per channel and per
// custodian of each hold, with the hold's bounds.
type held struct {
	kinds      []string
	ids        []uuid.UUID
	froms, tos []time.Time
}

func heldArgs(h chat.Held) held {
	out := held{kinds: []string{}, ids: []uuid.UUID{}, froms: []time.Time{}, tos: []time.Time{}}
	for _, one := range h {
		from, to := one.From, one.To
		if from.IsZero() {
			from = openFrom
		}
		if to.IsZero() {
			to = openTo
		}
		add := func(kind string, ids []uuid.UUID) {
			for _, id := range ids {
				out.kinds, out.ids = append(out.kinds, kind), append(out.ids, id)
				out.froms, out.tos = append(out.froms, from), append(out.tos, to)
			}
		}
		add("channel", one.Channels)
		add("custodian", one.Custodians)
	}
	return out
}

// LockHolds implements chat.Store.
func (s *Store) LockHolds(ctx context.Context) error { return s.q(ctx).LockHolds(ctx) }

// Covered implements chat.Store.
func (s *Store) Covered(ctx context.Context, messageID uuid.UUID, h chat.Held) (bool, error) {
	a := heldArgs(h)
	covered, err := s.q(ctx).MessageCovered(ctx, gen.MessageCoveredParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos, MessageID: messageID})
	return covered, schema.Err(err)
}

// KeepDeleted implements chat.Store; the caller runs it in InTx, before
// the versions go.
func (s *Store) KeepDeleted(ctx context.Context, messageID, by uuid.UUID, at time.Time) error {
	if err := s.q(ctx).KeepDeletedMessage(ctx, gen.KeepDeletedMessageParams{MessageID: messageID, DeletedBy: by, DeletedAt: at}); err != nil {
		return err
	}
	q := s.q(ctx)
	for _, keep := range []func(context.Context, uuid.UUID) error{
		q.KeepDeletedVersions, q.KeepDeletedReactions, q.KeepDeletedAcknowledgements, q.KeepDeletedAnswers,
		q.KeepDeletedSealedBallots,
	} {
		if err := keep(ctx, messageID); err != nil {
			return err
		}
	}
	// No hold keeps an anonymous choice (docs/explanation/documents-and-polls.md): the poll's rows stay
	// with the hold, sealed as at its closing.
	_, err := s.SealPoll(ctx, messageID)
	return err
}

// SealPoll implements polls.BallotBox; the caller runs it in InTx, in the
// api, which derives who voted (VoterIDs). A message that is no anonymous
// poll has no rows it changes; a closed poll returns its voters again.
func (s *Store) SealPoll(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	q := s.q(ctx)
	// Locked first: an erasure holding it changes the keys closing reads.
	p, err := q.LockPollSecret(ctx, messageID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	case p.Closed:
		return q.PollVoterIDs(ctx, messageID)
	}
	voters, votes, err := s.VoterIDs(ctx, messageID, p.Secret)
	if err != nil {
		return nil, err
	}
	if err := q.FoldPollChoices(ctx, messageID); err != nil {
		return nil, err
	}
	if err := q.ForgetPollSecret(ctx, messageID); err != nil {
		return nil, err
	}
	if err := q.RewritePollCounters(ctx, messageID); err != nil {
		return nil, err
	}
	if err := q.InsertPollVoters(ctx, gen.InsertPollVotersParams{MessageID: messageID, Voters: voters}); err != nil {
		return nil, err
	}
	// Its leavers go with the last open anonymous poll of the conversation
	// (the trigger on chat.anonymous_polls).
	return voters, q.ClosePollVoters(ctx, gen.ClosePollVotersParams{MessageID: messageID, Voters: safecast.IntToInt32(votes)})
}

// ExpiredRoots implements chat.Store: it locks the roots it chose, then
// drops those whose thread a reply committed meanwhile brings under a
// hold; in InTx.
func (s *Store) ExpiredRoots(
	ctx context.Context, before time.Time, channelID uuid.UUID, h chat.Held, after records.ExpiredRoot, limit int,
) ([]records.ExpiredRoot, error) {
	a := heldArgs(h)
	rows, err := s.q(ctx).ExpiredRoots(ctx, gen.ExpiredRootsParams{
		Before: before, Channel: channelID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos,
		AfterAt: after.CreatedAt, AfterID: after.ID, RowLimit: safecast.IntToInt32(min(limit, 10000)),
	})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	roots := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		roots[i] = r.ID
	}
	held, err := s.HeldThreads(ctx, roots, h)
	if err != nil {
		return nil, err
	}
	out := make([]records.ExpiredRoot, 0, len(rows))
	for _, r := range rows {
		if !slices.Contains(held, r.ID) {
			out = append(out, records.ExpiredRoot{ID: r.ID, ChannelID: r.ChannelID, CreatedAt: r.CreatedAt})
		}
	}
	return out, nil
}

// HeldThreads implements chat.Store.
func (s *Store) HeldThreads(ctx context.Context, roots []uuid.UUID, h chat.Held) ([]uuid.UUID, error) {
	a := heldArgs(h)
	return s.q(ctx).HeldThreads(ctx, gen.HeldThreadsParams{Roots: roots, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
}

// ReleaseUnheld implements chat.Store; the caller runs it in InTx. What
// the holds kept apart of a message none covers any more goes: what was
// taken back from it, and a deleted one's text, reactions,
// acknowledgements, answers and form.
func (s *Store) ReleaseUnheld(ctx context.Context, h chat.Held) (int, error) {
	a := heldArgs(h)
	if err := s.q(ctx).ReleaseWithdrawnReactions(ctx, gen.ReleaseWithdrawnReactionsParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}); err != nil {
		return 0, err
	}
	acks := gen.ReleaseWithdrawnAcknowledgementsParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := s.q(ctx).ReleaseWithdrawnAcknowledgements(ctx, acks); err != nil {
		return 0, err
	}
	answers := gen.ReleaseHeldAnswersParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := s.q(ctx).ReleaseHeldAnswers(ctx, answers); err != nil {
		return 0, err
	}
	replaced := gen.ReleaseReplacedAnswersParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := s.q(ctx).ReleaseReplacedAnswers(ctx, replaced); err != nil {
		return 0, err
	}
	ballots := gen.ReleaseHeldSealedBallotsParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := s.q(ctx).ReleaseHeldSealedBallots(ctx, ballots); err != nil {
		return 0, err
	}
	ids, err := s.q(ctx).ReleaseUnheld(ctx, gen.ReleaseUnheldParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	for _, del := range []func(context.Context, []uuid.UUID) error{
		s.q(ctx).DeleteInteractionAnswersOf, s.q(ctx).DeleteInteractionsOf, s.q(ctx).DeleteSealedPollsOf,
		s.q(ctx).DeleteSealedAnonymousPollsOf,
	} {
		if err := del(ctx, ids); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// HeldPartsOf implements chat.Store.
func (s *Store) HeldPartsOf(ctx context.Context, ids []uuid.UUID) (records.HeldParts, error) {
	out := records.HeldParts{Reactions: map[uuid.UUID][]chat.Reaction{}, Acknowledgements: map[uuid.UUID][]chat.Acknowledgement{}}
	rs, err := s.q(ctx).WithdrawnReactionsOf(ctx, ids)
	if err != nil {
		return out, err
	}
	for _, r := range rs {
		out.Reactions[r.MessageID] = append(out.Reactions[r.MessageID],
			chat.Reaction{MessageID: r.MessageID, Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.CreatedAt, WithdrawnAt: zeroIfNil(r.WithdrawnAt)})
	}
	as, err := s.q(ctx).WithdrawnAcknowledgementsOf(ctx, ids)
	if err != nil {
		return out, err
	}
	for _, a := range as {
		out.Acknowledgements[a.MessageID] = append(out.Acknowledgements[a.MessageID],
			chat.Acknowledgement{MessageID: a.MessageID, UserID: a.UserID, At: a.CreatedAt, WithdrawnAt: zeroIfNil(a.WithdrawnAt)})
	}
	kept, err := s.q(ctx).KeptAnswersOf(ctx, ids)
	if err != nil {
		return out, err
	}
	live := make([]gen.ChatInteractionAnswer, len(kept))
	for i, a := range kept {
		live[i] = gen.ChatInteractionAnswer(a)
	}
	if out.Answers, err = answersByMessage(live); err != nil {
		return out, err
	}
	// The votes later votes replaced on held polls, with when.
	replaced, err := s.q(ctx).ReplacedAnswersOf(ctx, ids)
	if err != nil {
		return out, err
	}
	for _, r := range replaced {
		as, err := schema.InteractionAnswers([]gen.ChatInteractionAnswer{{
			MessageID: r.MessageID, UserID: r.UserID, Action: r.Action, Values: r.Values, AnsweredAt: r.AnsweredAt,
		}})
		if err != nil {
			return out, err
		}
		as[0].ReplacedAt = r.ReplacedAt
		out.Answers[r.MessageID] = append(out.Answers[r.MessageID], as[0])
	}
	// Each list comes oldest first; the replaced votes join the kept answers
	// in that order.
	for _, answers := range out.Answers {
		slices.SortStableFunc(answers, func(a, b chat.InteractionAnswer) int {
			return cmp.Or(a.AnsweredAt.Compare(b.AnsweredAt), a.UserID.Compare(b.UserID))
		})
	}
	out.Ballots, err = s.heldBallotsOf(ctx, ids)
	return out, err
}

// AnswersOfMessages implements chat.Store.
func (s *Store) AnswersOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.InteractionAnswer, error) {
	rows, err := s.q(ctx).AnswersOfMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	return answersByMessage(rows)
}

// HeldAnonymousPolls implements chat.Store.
func (s *Store) HeldAnonymousPolls(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*records.AnonymousPoll, error) {
	rows, err := s.q(ctx).HeldAnonymousPolls(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*records.AnonymousPoll, len(rows))
	for _, r := range rows {
		counts, err := schema.ClosedCounts(r.Voters, r.Counts)
		if err != nil {
			return nil, err
		}
		voters := r.VoterIds
		if !r.Voters.Valid {
			// Open: no row names its voters; the api derives them.
			if voters, _, err = s.VoterIDs(ctx, r.MessageID, r.Secret); err != nil {
				return nil, err
			}
		}
		out[r.MessageID] = &records.AnonymousPoll{Voters: voters, Counts: counts}
	}
	return out, s.heldAnonymousBallots(ctx, ids, out)
}

// answersByMessage groups answer rows by message.
func answersByMessage(rows []gen.ChatInteractionAnswer) (map[uuid.UUID][]chat.InteractionAnswer, error) {
	answers, err := schema.InteractionAnswers(rows)
	out := map[uuid.UUID][]chat.InteractionAnswer{}
	for _, a := range answers {
		out[a.MessageID] = append(out[a.MessageID], a)
	}
	return out, err
}

// HeldMessagesAfter implements chat.Store.
func (s *Store) HeldMessagesAfter(ctx context.Context, h chat.Hold, channelID, after uuid.UUID, limit int) ([]chat.Message, error) {
	a := heldArgs(chat.Held{h})
	rows, err := s.q(ctx).HeldMessagesAfter(ctx, gen.HeldMessagesAfterParams{
		After: after, Channel: channelID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos,
		RowLimit: safecast.IntToInt32(min(limit, 1000)),
	})
	out := make([]chat.Message, len(rows))
	for i, r := range rows {
		out[i] = schema.Message(r.ChatMessage)
	}
	return out, err
}

// VersionsOfMessages implements chat.Store.
func (s *Store) VersionsOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Version, error) {
	rows, err := s.q(ctx).VersionsOfMessages(ctx, ids)
	out := map[uuid.UUID][]chat.Version{}
	for _, v := range rows {
		out[v.MessageID] = append(out[v.MessageID], schema.Version(v))
	}
	return out, err
}

// HeldDeletions implements chat.Store.
func (s *Store) HeldDeletions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]records.Deletion, error) {
	rows, err := s.q(ctx).HeldDeletions(ctx, ids)
	out := map[uuid.UUID]records.Deletion{}
	for _, r := range rows {
		out[r.MessageID] = records.Deletion{By: r.DeletedBy, At: r.DeletedAt, Cards: schema.Cards(r.Cards), Command: schema.FromJSON[chat.Command](r.Command)}
	}
	return out, err
}

// HeldAttachmentsOf implements chat.Store.
func (s *Store) HeldAttachmentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Attachment, error) {
	rows, err := s.q(ctx).HeldAttachmentsOf(ctx, ids)
	out := map[uuid.UUID][]chat.Attachment{}
	for _, r := range rows {
		a := schema.Attachment(r.ChatAttachment)
		out[a.MessageID] = append(out[a.MessageID], a)
	}
	return out, err
}

// HeldCountsBy implements chat.Store.
func (s *Store) HeldCountsBy(ctx context.Context, person uuid.UUID, h chat.Held) (records.HeldCounts, error) {
	a := heldArgs(h)
	r, err := s.q(ctx).HeldCountsBy(ctx, gen.HeldCountsByParams{Person: person, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
	return records.HeldCounts{Messages: int(r.Messages), Files: int(r.Files), Reactions: int(r.Reactions)}, err
}

// HeldAmong implements chat.Store.
func (s *Store) HeldAmong(ctx context.Context, ids []uuid.UUID, h chat.Held) ([]uuid.UUID, error) {
	a := heldArgs(h)
	return s.q(ctx).HeldAmong(ctx, gen.HeldAmongParams{MessageIds: ids, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
}

// ChannelsNamed implements chat.Store.
func (s *Store) ChannelsNamed(ctx context.Context, text string, limit int) ([]chat.Channel, error) {
	pattern := ""
	if text != "" {
		pattern = schema.Like(text) + "%"
	}
	rows, err := s.q(ctx).ChannelsNamed(ctx, gen.ChannelsNamedParams{Pattern: pattern, RowLimit: safecast.IntToInt32(min(limit, 100))})
	out := make([]chat.Channel, len(rows))
	for i, r := range rows {
		out[i] = schema.Channel(r)
	}
	return out, err
}

// HeldChannels implements chat.Store.
func (s *Store) HeldChannels(ctx context.Context, h chat.Hold) ([]uuid.UUID, error) {
	a := heldArgs(chat.Held{h})
	return s.q(ctx).HeldChannels(ctx, gen.HeldChannelsParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
}

// ChannelsByIDs implements chat.Store.
func (s *Store) ChannelsByIDs(ctx context.Context, ids []uuid.UUID) ([]chat.Channel, error) {
	rows, err := s.q(ctx).ChannelsByIDs(ctx, ids)
	out := make([]chat.Channel, len(rows))
	for i, r := range rows {
		out[i] = schema.Channel(r)
	}
	return out, err
}

// zeroIfNil is t, the zero time for none: kept with a deletion, not taken
// back.
func zeroIfNil(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

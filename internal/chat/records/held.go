// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"io"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// HoldStore is what legal holds need of the store beyond chat's own
// (docs/explanation/legal-holds.md).
type HoldStore interface {
	// ReleaseUnheld drops what holds kept of messages held no longer
	// covers: the text, reactions, acknowledgements and answers of
	// deleted ones, so the purge takes their files, and the reactions and
	// acknowledgements taken back from any; it returns how many deleted
	// messages it released.
	ReleaseUnheld(ctx context.Context, held chat.Held) (int, error)
	// HeldMessagesAfter lists up to limit messages hold covers, deleted
	// ones among them, with ids after after, by id, in channelID or, for
	// the zero id, in every channel.
	HeldMessagesAfter(ctx context.Context, hold chat.Hold, channelID, after uuid.UUID, limit int) ([]chat.Message, error)
	// VersionsOfMessages lists every version of the messages, those a
	// hold kept of deleted ones among them, oldest first.
	VersionsOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Version, error)
	// HeldDeletions names who deleted those of ids a hold kept, and when.
	HeldDeletions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Deletion, error)
	// HeldAttachmentsOf lists the files of the messages: those not
	// deleted, and those of deleted messages a hold kept.
	HeldAttachmentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Attachment, error)
	// HeldPartsOf lists what the holds keep apart of those of ids, each
	// list oldest first: the reactions and acknowledgements taken back
	// while held (WithdrawnAt), the votes later votes replaced on a held
	// poll (ReplacedAt), and the reactions, acknowledgements and answers
	// of deleted messages and of erased people.
	HeldPartsOf(ctx context.Context, ids []uuid.UUID) (HeldParts, error)
	// AnswersOfMessages lists the answers to those of ids, oldest first.
	AnswersOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.InteractionAnswer, error)
	// SealedBallotsOfMessages lists the current ballots of the sealed polls
	// among ids, oldest first.
	SealedBallotsOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error)
	// HeldAnonymousPolls returns what a hold keeps of the anonymous polls
	// among ids.
	HeldAnonymousPolls(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*AnonymousPoll, error)
	// ChannelsNamed lists up to limit public and private channels whose
	// name starts with text, ignoring case, by name.
	ChannelsNamed(ctx context.Context, text string, limit int) ([]chat.Channel, error)
	// HeldChannels lists the conversations hold covers a message in.
	HeldChannels(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error)
	// DirectChannelsOf lists the direct conversations the account is a
	// member of.
	DirectChannelsOf(ctx context.Context, userID uuid.UUID) ([]chat.Channel, error)
	// ChannelsByIDs returns the channels of ids that exist, by id.
	ChannelsByIDs(ctx context.Context, ids []uuid.UUID) ([]chat.Channel, error)
	// HeldAmong lists which of ids held keeps.
	HeldAmong(ctx context.Context, ids []uuid.UUID, held chat.Held) ([]uuid.UUID, error)
	// HeldCountsBy counts what held keeps that person wrote, uploaded or
	// reacted with.
	HeldCountsBy(ctx context.Context, person uuid.UUID, held chat.Held) (HeldCounts, error)
}

// markKept marks the answers that only a hold keeps.
func markKept(answers map[uuid.UUID][]chat.InteractionAnswer) {
	for _, as := range answers {
		for i := range as {
			as[i].Kept = true
		}
	}
}

// HeldParts is what the holds keep apart of messages, by message
// (HoldStore.HeldPartsOf).
type HeldParts struct {
	Reactions        map[uuid.UUID][]chat.Reaction
	Acknowledgements map[uuid.UUID][]chat.Acknowledgement
	Answers          map[uuid.UUID][]chat.InteractionAnswer
	// Ballots are a sealed poll's ballots that left the chat: replaced
	// (ReplacedAt), with the deleted poll or with the erased voter.
	Ballots map[uuid.UUID][]chat.SealedBallot
}

// Deletion is who deleted a message a hold kept, and when, with the cards
// the delete took from the message (its versions stay apart).
type Deletion struct {
	By    uuid.UUID
	At    time.Time
	Cards []rich.Card
}

// HeldCounts is what the holds keep of a person: the messages they wrote,
// the files they uploaded to held messages and their reactions on them.
type HeldCounts struct {
	Messages, Files, Reactions int
}

// HeldMessage is a message as a hold's export shows it: every version
// (its edits), who deleted it, its files and reactions. Encrypted marks a
// message of an end-to-end encrypted channel, whose versions are the
// ciphertext the server holds (docs/adr/0006-end-to-end-encryption.md).
type HeldMessage struct {
	chat.Message
	Versions    []chat.Version
	Deletion    *Deletion
	Attachments []chat.Attachment
	// Reactions and Acknowledgements (who acknowledged a message that
	// asks for it) include those taken back while a hold covered it
	// (WithdrawnAt), by when they were given.
	Reactions        []chat.Reaction
	Acknowledgements []chat.Acknowledgement
	// Answers are the answers to its buttons and form, those the hold kept
	// apart among them.
	Answers []chat.InteractionAnswer
	// Anonymous is set for an anonymous poll, which keeps no answer.
	Anonymous *AnonymousPoll
	// Ballots are a sealed poll's ballots as ciphertext, those the hold
	// kept apart among them (Kept, ReplacedAt), by when they were cast.
	Ballots   []chat.SealedBallot
	Encrypted bool
}

// AnonymousPoll is what a hold keeps of an anonymous poll (docs/explanation/documents-and-polls.md): the
// counts its readers see (nil until they show) and who voted, by
// account, without times; never who chose what.
type AnonymousPoll struct {
	Counts map[string]int
	Voters []uuid.UUID
}

// heldPage is how many messages HeldMessages reads at once.
const heldPage = 500

// HeldMessages returns every message hold covers in channelID (the zero
// id: in every channel), oldest first, read a page at a time while the
// sequence is consumed, for the hold's export. It checks no caller; the
// holds module does.
func (s *Service) HeldMessages(ctx context.Context, hold chat.Hold, channelID uuid.UUID) iter.Seq2[HeldMessage, error] {
	return func(yield func(HeldMessage, error) bool) {
		encrypted := map[uuid.UUID]bool{}
		for after := (uuid.UUID{}); ; {
			page, err := s.heldPage(ctx, hold, channelID, after, encrypted)
			if err != nil {
				yield(HeldMessage{}, err)
				return
			}
			for _, m := range page {
				if !yield(m, nil) {
					return
				}
			}
			if len(page) < heldPage {
				return
			}
			after = page[len(page)-1].ID
		}
	}
}

// idsOf are the ids of messages, after noting in encrypted whether each
// one's channel is end-to-end encrypted.
func (s *Service) idsOf(ctx context.Context, messages []chat.Message, encrypted map[uuid.UUID]bool) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(messages))
	for i, m := range messages {
		ids[i] = m.ID
		if _, ok := encrypted[m.ChannelID]; ok {
			continue
		}
		c, err := s.store.ChannelByID(ctx, m.ChannelID)
		if err != nil {
			return nil, err
		}
		encrypted[m.ChannelID] = c.Encrypted
	}
	return ids, nil
}

// heldPage reads one page of HeldMessages with what hangs on each
// message; encrypted caches the channels' encryption.
func (s *Service) heldPage(ctx context.Context, hold chat.Hold, channelID, after uuid.UUID, encrypted map[uuid.UUID]bool) ([]HeldMessage, error) {
	messages, err := s.store.HeldMessagesAfter(ctx, hold, channelID, after, heldPage)
	if err != nil || len(messages) == 0 {
		return nil, err
	}
	ids, err := s.idsOf(ctx, messages, encrypted)
	if err != nil {
		return nil, err
	}
	versions, err := s.store.VersionsOfMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	deletions, err := s.store.HeldDeletions(ctx, ids)
	if err != nil {
		return nil, err
	}
	files, err := s.store.HeldAttachmentsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	reactions, err := s.store.ReactionsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	acks, err := s.store.AcknowledgementsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	kept, err := s.store.HeldPartsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	answers, err := s.store.AnswersOfMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	anonymous, ballots, err := s.heldPolls(ctx, ids)
	if err != nil {
		return nil, err
	}
	markKept(kept.Answers)
	out := make([]HeldMessage, len(messages))
	for i, m := range messages {
		out[i] = HeldMessage{Message: m, Versions: versions[m.ID], Attachments: files[m.ID], Encrypted: encrypted[m.ChannelID], Anonymous: anonymous[m.ID],
			Ballots:          withKept(ballots[m.ID], kept.Ballots[m.ID], func(b chat.SealedBallot) time.Time { return b.CastAt }),
			Reactions:        withKept(reactions[m.ID], kept.Reactions[m.ID], func(r chat.Reaction) time.Time { return r.CreatedAt }),
			Acknowledgements: withKept(acks[m.ID], kept.Acknowledgements[m.ID], func(a chat.Acknowledgement) time.Time { return a.At }),
			Answers:          withKept(answers[m.ID], kept.Answers[m.ID], func(a chat.InteractionAnswer) time.Time { return a.AnsweredAt })}
		if d, ok := deletions[m.ID]; ok {
			out[i].Deletion = &d
			// A hold keeps what the delete cleared: the cards with the text.
			out[i].Cards = d.Cards
		}
	}
	return out, nil
}

// heldPolls reads what a hold keeps of the polls among ids that keep no
// answers: an anonymous poll's tally and voters, a sealed poll's ballots.
func (s *Service) heldPolls(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*AnonymousPoll, map[uuid.UUID][]chat.SealedBallot, error) {
	anonymous, err := s.store.HeldAnonymousPolls(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	ballots, err := s.store.SealedBallotsOfMessages(ctx, ids)
	return anonymous, ballots, err
}

// HeldConversation is a channel a hold's export names, with its members
// now. It checks no caller.
func (s *Service) HeldConversation(ctx context.Context, channelID uuid.UUID) (chat.Channel, []chat.Member, error) {
	c, err := s.store.ChannelByID(ctx, channelID)
	if err != nil {
		return chat.Channel{}, nil, err
	}
	members, err := s.store.MembersOfChannel(ctx, channelID)
	return c, members, err
}

// OpenHeldFile opens the bytes of a file HeldMessages listed, for the
// export; the caller closes it. It checks no caller.
func (s *Service) OpenHeldFile(ctx context.Context, a chat.Attachment) (io.ReadCloser, error) {
	r, _, err := s.k.Blobs().Get(ctx, a.BlobKey())
	return r, err
}

// ReleaseUnheld drops what holds kept of messages none of the
// holds in force covers any more, under the holds' lock, so the purge
// takes their files; the retention sweep runs it. It checks no caller.
func (s *Service) ReleaseUnheld(ctx context.Context) (int, error) {
	var n int
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		held, err := s.k.HeldNow(ctx, tx)
		if err == nil {
			n, err = tx.ReleaseUnheld(ctx, held)
		}
		return err
	})
	return n, err
}

// HeldOf counts what the holds in force keep of a person, for their
// erasure to name (GDPR Art. 17(3)(e)). It checks no caller.
func (s *Service) HeldOf(ctx context.Context, person uuid.UUID, held chat.Held) (HeldCounts, error) {
	if len(held) == 0 {
		return HeldCounts{}, nil
	}
	return s.store.HeldCountsBy(ctx, person, held)
}

// HeldAmong lists which of the messages ids the holds in force keep, for a
// module that removes what it derived from messages (a channel's record,
// an assistant's summary) by retention, an erasure or a person's request:
// it keeps what this names, so one rule decides (chat.Hold.Covers). The
// caller holds chat.HoldsLock shared in its own transaction around the
// question and its removal. It checks no caller.
func (s *Service) HeldAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	held, err := s.k.Held(ctx)
	if err != nil || len(held) == 0 || len(ids) == 0 {
		return []uuid.UUID{}, err
	}
	return s.store.HeldAmong(ctx, ids, held)
}

// ChannelsNamed lists up to limit public and private channels, archived
// ones too, whose name starts with text, by name: the channel picker of a
// legal hold, which no membership limits. It checks no caller; the holds
// module allows only a compliance account.
func (s *Service) ChannelsNamed(ctx context.Context, text string, limit int) ([]chat.Channel, error) {
	return s.store.ChannelsNamed(ctx, text, limit)
}

// ChannelsByID returns the channels of ids that exist, for a hold that
// names them. It checks no caller.
func (s *Service) ChannelsByID(ctx context.Context, ids []uuid.UUID) ([]chat.Channel, error) {
	if len(ids) == 0 {
		return []chat.Channel{}, nil
	}
	return s.store.ChannelsByIDs(ctx, ids)
}

// HeldConversations lists the conversations of a hold's export: its
// channels and every conversation it covers a message in, by id. It
// checks no caller.
func (s *Service) HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	ids, err := s.store.HeldChannels(ctx, hold)
	if err != nil {
		return nil, err
	}
	for _, id := range hold.Channels {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids, nil
}

// HeldScope is what the holds in force keep of what a module keeps by
// conversation and person rather than by message (an assistant's
// workspace files): the channels a hold names, the direct conversations
// of its custodians, and the custodians. It ignores a hold's time bounds,
// so it keeps more rather than less. Both lists are non-nil.
type HeldScope struct {
	Channels, Custodians []uuid.UUID
}

// HeldScope reads the holds in force as a HeldScope. The caller holds
// chat.HoldsLock shared in its own transaction around the question and
// its removal. It checks no caller.
func (s *Service) HeldScope(ctx context.Context) (HeldScope, error) {
	out := HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}
	held, err := s.k.Held(ctx)
	if err != nil {
		return HeldScope{}, err
	}
	for _, h := range held {
		out.Channels = append(out.Channels, h.Channels...)
		out.Custodians = append(out.Custodians, h.Custodians...)
	}
	slices.SortFunc(out.Custodians, uuid.UUID.Compare)
	out.Custodians = slices.Compact(out.Custodians)
	for _, person := range out.Custodians {
		direct, err := s.store.DirectChannelsOf(ctx, person)
		if err != nil {
			return HeldScope{}, err
		}
		for _, c := range direct {
			out.Channels = append(out.Channels, c.ID)
		}
	}
	slices.SortFunc(out.Channels, uuid.UUID.Compare)
	out.Channels = slices.Compact(out.Channels)
	return out, nil
}

// withKept merges what was taken back while held into what stays,
// by when it was given (at).
func withKept[T any](stays, withdrawn []T, at func(T) time.Time) []T {
	if len(withdrawn) == 0 {
		return stays
	}
	out := slices.Concat(stays, withdrawn)
	slices.SortStableFunc(out, func(a, b T) int { return at(a).Compare(at(b)) })
	return out
}

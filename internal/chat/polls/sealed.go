// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Sealed polls (docs/explanation/documents-and-polls.md, "Polls, sealed"): in an end-to-end encrypted
// channel the poll's question and options are sealed in its message, and
// each ballot is a ciphertext of the channel's group that names the poll
// inside. The server cannot read either, so it bounds what it can: one
// ballot per member, replaced only where votes are changeable (a hold
// keeps the replaced ones), none after the poll closed, only from people
// who are members, each in the group's current epoch. Members' devices
// tally; the server learns who voted and when, never what.

// BallotBoxSealed is what sealed ballots need of a transaction.
type BallotBoxSealed interface {
	// SealedPollForUpdate reads a sealed poll and locks it until the end of
	// the transaction; ErrNotFound for a message that is none.
	SealedPollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.SealedPoll, error)
	// CastSealedBallot stores b as its voter's only ballot, false when they
	// have one; with replace in place of it, which with keep leaves the
	// chat for the legal holds with b's time as when it was replaced.
	CastSealedBallot(ctx context.Context, b chat.SealedBallot, replace, keep bool) (bool, error)
	// MarkSealedPollClosed notes when the poll was closed by hand; a
	// closed one stays as it is.
	MarkSealedPollClosed(ctx context.Context, messageID uuid.UUID, at time.Time) error
	// SealedBallotsAfter lists up to limit ballots of the poll whose voter
	// sorts after after, by voter.
	SealedBallotsAfter(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.SealedBallot, error)
}

// ErrAnonymousSealed refuses an anonymous poll in an encrypted channel:
// its ballots need blind signatures, which wait for an outside review of
// their design (docs/explanation/encryption.md, "Polls and documents").
var ErrAnonymousSealed = fmt.Errorf(
	"%w: sealedPoll.ballot: anonymous polls come to end-to-end encrypted channels only after an outside review of their design; open ballots work",
	chat.ErrInvalidInput)

// PrepareSealed checks the sealed poll a sealed message is posted with
// against its rules and the workspace's (who creates polls) and fills in
// its defaults, before the post's transaction stores it (AttachSealed).
func PrepareSealed(ctx context.Context, k chat.Kernel, in *chat.NewMessage) error {
	p := in.SealedPoll
	if p == nil {
		return nil
	}
	if in.Sealed == nil {
		return fmt.Errorf("%w: sealedPoll: only with ciphertext, in an end-to-end encrypted channel", chat.ErrInvalidInput)
	}
	p.Votes, p.Ballot = cmp.Or(p.Votes, chat.VotesChangeable), cmp.Or(p.Ballot, chat.BallotOpen)
	switch {
	case !slices.Contains(Votes, p.Votes):
		return fmt.Errorf("%w: sealedPoll.votes: one of %s", chat.ErrInvalidInput, joined(Votes))
	case p.Ballot == chat.BallotAnonymous:
		return ErrAnonymousSealed
	case p.Ballot != chat.BallotOpen:
		return fmt.Errorf("%w: sealedPoll.ballot: open", chat.ErrInvalidInput)
	case p.ClosesAt != nil && !p.ClosesAt.After(k.Now()):
		return fmt.Errorf("%w: sealedPoll.closesAt: in the future", chat.ErrInvalidInput)
	}
	rules, err := k.Rules(ctx)
	if err != nil {
		return err
	}
	return chat.MayCreatePolls(ctx, rules)
}

// AttachSealed stores the sealed poll of a message in its post's
// transaction.
func AttachSealed(ctx context.Context, tx chat.Store, m chat.Message, in chat.NewMessage) error {
	if in.SealedPoll == nil {
		return nil
	}
	return tx.InsertSealedPoll(ctx, sealedOf(m, *in.SealedPoll))
}

// PostedSealed is the view of the sealed poll a message was just posted
// with: no ballots yet, and its author may vote.
func PostedSealed(m chat.Message, in chat.NewMessage, now time.Time) *chat.SealedPollView {
	if in.SealedPoll == nil {
		return nil
	}
	return chat.SealedPollViewOf(sealedOf(m, *in.SealedPoll), chat.BallotCount{}, true, now)
}

func sealedOf(m chat.Message, p chat.NewSealedPoll) chat.SealedPoll {
	return chat.SealedPoll{MessageID: m.ID, Votes: p.Votes, Ballot: p.Ballot, ClosesAt: p.ClosesAt}
}

// CastSealedBallot stores the caller's ballot on a sealed poll: a member
// who may answer in the channel, and a person (Voter), in the group's
// current epoch (chat.Epochs). One per voter; with in.Replace it replaces
// the earlier one where votes are changeable, and a hold covering the
// poll keeps the replaced one. None once the poll closed. Readers hear
// interaction.answered; it is audited as a vote on an open poll is.
func (s *Service) CastSealedBallot(ctx context.Context, messageID uuid.UUID, in chat.SealedVoting) (chat.MessageView, error) {
	ciphertext, err := chat.NormalizeBallot(in.Ciphertext)
	if err != nil {
		return chat.MessageView{}, err
	}
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	switch {
	case m.Deleted():
		return chat.MessageView{}, chat.ErrNotFound
	case !a.Joined():
		return chat.MessageView{}, chat.ErrForbidden
	}
	if err := chat.CiphertextWritable(a.Channel); err != nil {
		return chat.MessageView{}, err
	}
	if err := s.k.MayAct(ctx, a, chat.ActAnswer); err != nil {
		return chat.MessageView{}, err
	}
	if err := Voter(ctx, s.k, a.Caller.UserID); err != nil {
		return chat.MessageView{}, err
	}
	b := chat.SealedBallot{MessageID: messageID, UserID: a.Caller.UserID, Ciphertext: ciphertext, CastAt: s.k.Now()}
	err = s.k.Admits(ctx, m.ChannelID, in.Epoch, func(ctx context.Context, _ int32) error {
		return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
			return s.cast(ctx, tx, events, a, m, b, in.Replace)
		})
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.InteractionAnswered, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	return s.k.View(ctx, messageID)
}

// cast stores b in tx: refused once the voter of a left the channel or
// the poll was deleted (either may commit after the checks outside the
// transaction), once the poll closed, and a second ballot unless replace
// on a changeable poll. It takes the channel's key share, the message and
// then the poll, the order of the other writes.
func (s *Service) cast(ctx context.Context, tx Store, events *chat.Events, a chat.Access, m chat.Message, b chat.SealedBallot, replace bool) error {
	if err := chat.StillMember(ctx, tx, a); err != nil {
		return err
	}
	locked, err := tx.MessageForUpdate(ctx, m.ID)
	if err != nil {
		return err
	}
	if locked.Deleted() {
		return chat.ErrNotFound
	}
	p, err := tx.SealedPollForUpdate(ctx, m.ID)
	if err != nil {
		return err
	}
	if p.Closed(b.CastAt) {
		return fmt.Errorf("%w: the poll closed", chat.ErrConflict)
	}
	if replace && p.Votes != chat.VotesChangeable {
		return fmt.Errorf("%w: replace: only a ballot on a poll whose votes are changeable", chat.ErrConflict)
	}
	keep := false
	if replace {
		if keep, err = s.k.CoveredNow(ctx, tx, m.ID); err != nil {
			return err
		}
	}
	stored, err := tx.CastSealedBallot(ctx, b, replace, keep)
	if err != nil {
		return err
	}
	if !stored {
		return fmt.Errorf("%w: voted already", chat.ErrConflict)
	}
	events.Add(chat.InteractionEvent(chat.InteractionAnswered, m, b.UserID))
	return nil
}

// SealedBallots lists a page of a sealed poll's ballots to a reader of its
// channel: its ballots are open, and only members' devices open them.
func (s *Service) SealedBallots(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.SealedBallot], error) {
	m, _, err := s.k.ReadMessage(ctx, messageID)
	if err != nil {
		return chat.Page[chat.SealedBallot]{}, err
	}
	if m.Deleted() {
		return chat.Page[chat.SealedBallot]{}, chat.ErrNotFound
	}
	found, err := s.store.SealedPollsOf(ctx, []uuid.UUID{messageID})
	if err != nil {
		return chat.Page[chat.SealedBallot]{}, err
	}
	if _, ok := found[messageID]; !ok {
		return chat.Page[chat.SealedBallot]{}, chat.ErrNotFound
	}
	items, err := s.store.SealedBallotsAfter(ctx, messageID, after, limit+1)
	if err != nil {
		return chat.Page[chat.SealedBallot]{}, err
	}
	return chat.PageOf(items, limit, func(b chat.SealedBallot) uuid.UUID { return b.UserID }), nil
}

// CloseSealed closes a sealed poll before its time: its sender while a
// member, or an owner of its channel. Closing again changes nothing.
// Readers hear poll.closed; no decision follows, as the server cannot
// read the result.
func (s *Service) CloseSealed(ctx context.Context, messageID uuid.UUID) (chat.MessageView, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	switch {
	case m.Deleted():
		return chat.MessageView{}, chat.ErrNotFound
	case !a.Joined() || m.AuthorID != a.Caller.UserID && !a.Owner():
		return chat.MessageView{}, chat.ErrForbidden
	}
	if err := chat.CiphertextWritable(a.Channel); err != nil {
		return chat.MessageView{}, err
	}
	closed := false
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		p, err := tx.SealedPollForUpdate(ctx, messageID)
		if err != nil || p.ClosedAt != nil {
			return err
		}
		closed = true
		events.Add(chat.MessageEvent(chat.PollClosed, m))
		return tx.MarkSealedPollClosed(ctx, messageID, s.k.Now())
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	// Closing again changes nothing, so nothing is audited.
	if closed {
		s.k.Record(ctx, a.Caller, audit.InteractionUpdated, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
	}
	return s.k.View(ctx, messageID)
}

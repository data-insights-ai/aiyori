// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Anonymous sealed polls (docs/explanation/documents-and-polls.md,
// "Anonymous ballots"; docs/reference/anonymous-ballots.md): a member
// takes one blind-signed token, with their session and signed by their
// device, and their device casts the ballot with the token later, on a
// request that names nobody. The server knows who took a token and holds
// the ballots; it cannot join the two by what either says, and writes
// nothing (no time, event, log or audit entry) that would let it by when
// they came. Both lists show only once the poll closed.

// An anonymous poll is open at least MinAnonymousOpen, so ballots of
// several members share the time a device waits before it casts one, and
// at most MaxAnonymousOpen, as each device keeps the poll's secret until
// it closed.
const (
	MinAnonymousOpen = 15 * time.Minute
	MaxAnonymousOpen = 30 * 24 * time.Hour
)

// keysAtOnce is how many keys an api replica makes at once: one takes a
// core for up to a second.
const keysAtOnce = 2

// errBallot refuses a ballot without saying whether its poll exists.
var errBallot = fmt.Errorf("%w: ballot: not of an open poll, or its token or signature does not verify", chat.ErrInvalidInput)

// errAnonymousOnly refuses an open ballot, and closing by hand, on an
// anonymous sealed poll: ballots are still on their way until closesAt,
// and who closes it early would choose whose count.
var errAnonymousOnly = fmt.Errorf("%w: an anonymous poll takes ballots with a token only and closes at its closesAt", chat.ErrConflict)

// BlindBox is what anonymous sealed polls keep; chat's postgres store
// implements it.
type BlindBox interface {
	// BallotKeyOf is the person's unused key made after since, without its
	// private half; ErrNotFound without one.
	BallotKeyOf(ctx context.Context, userID uuid.UUID, since time.Time) (chat.BallotKey, error)
	// DeleteBallotKeys deletes every unused key made before since.
	DeleteBallotKeys(ctx context.Context, since time.Time) error
	// InsertBallotKey keeps a new key of the person at now and deletes
	// every key made before since; ErrConflict when they have one.
	InsertBallotKey(ctx context.Context, userID uuid.UUID, k chat.BallotKey, now, since time.Time) error
	// AnonymousPollForUpdate locks the poll until the end of the
	// transaction; ErrNotFound for a message that is none.
	AnonymousPollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.SigningPoll, error)
	// AnonymousPollOf is what a ballot of the poll is checked against, read
	// without a lock; ErrNotFound for a deleted message too.
	AnonymousPollOf(ctx context.Context, messageID uuid.UUID) (chat.BallotPoll, error)
	// AnonymousPollForBallot reads the poll of a message that is not
	// deleted and keeps it open until the end of the transaction.
	AnonymousPollForBallot(ctx context.Context, messageID uuid.UUID) (chat.SealedPoll, error)
	// BallotTokenOf is the person's token request; ErrNotFound without one.
	BallotTokenOf(ctx context.Context, messageID, userID uuid.UUID) (chat.BallotToken, error)
	InsertBallotToken(ctx context.Context, t chat.BallotToken) error
	// CastAnonymousBallot stores b as its key's only ballot, or with
	// changeable in place of one with a lower revision; false when it did
	// neither and the one there is another.
	CastAnonymousBallot(ctx context.Context, b chat.AnonymousBallot, changeable bool) (bool, error)
	// DueAnonymousPolls lists up to limit open ones whose closesAt came.
	DueAnonymousPolls(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// CloseAnonymousPoll closes the poll, deletes its private key, writes
	// its tokens and ballots anew in the order of their keys, and deletes
	// the ballots where they are fewer than fewest; it returns who took a
	// token, by account.
	CloseAnonymousPoll(ctx context.Context, messageID uuid.UUID, at time.Time, fewest int) ([]uuid.UUID, error)
	// BallotTokensAfter lists up to limit tokens after a person's, by
	// person, and how many more were erased with theirs.
	BallotTokensAfter(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.BallotToken, int, error)
	// AnonymousBallotsAfter lists up to limit ballots after a key, by key.
	AnonymousBallotsAfter(ctx context.Context, messageID uuid.UUID, after []byte, limit int) ([]chat.AnonymousBallot, error)
}

// prepareAnonymous checks the times and the key of a new anonymous sealed
// poll.
func prepareAnonymous(p *chat.NewSealedPoll, now time.Time) error {
	switch {
	case p.KeyID == (uuid.UUID{}):
		return fmt.Errorf("%w: sealedPoll.keyId: an anonymous poll needs a key (createBallotKey)", chat.ErrInvalidInput)
	case len(p.Digest) != blind.DigestSize:
		return fmt.Errorf("%w: sealedPoll.digest: an anonymous poll needs its digest, 32 bytes", chat.ErrInvalidInput)
	case p.ClosesAt == nil || p.ClosesAt.Before(now.Add(MinAnonymousOpen)) || p.ClosesAt.After(now.Add(MaxAnonymousOpen)):
		return fmt.Errorf("%w: sealedPoll.closesAt: an anonymous poll closes 15 minutes to 30 days from now", chat.ErrInvalidInput)
	}
	return nil
}

// BallotKey makes the caller a key to post an anonymous sealed poll with,
// or returns their unused one, for whoever may create polls.
func (s *Service) BallotKey(ctx context.Context) (chat.BallotKey, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.BallotKey{}, err
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return chat.BallotKey{}, err
	}
	if err := chat.MayCreatePolls(ctx, rules); err != nil {
		return chat.BallotKey{}, err
	}
	since := func() time.Time { return s.k.Now().Add(-chat.BallotKeyAge) }
	k, err := s.store.BallotKeyOf(ctx, p.UserID, since())
	if !errors.Is(err, chat.ErrNotFound) {
		return k, err
	}
	select {
	case s.keys <- struct{}{}:
		defer func() { <-s.keys }()
	case <-ctx.Done():
		return chat.BallotKey{}, ctx.Err()
	}
	k = chat.BallotKey{ID: uuid.New()}
	if k.Private, k.Public, err = blind.NewKey(); err != nil {
		return chat.BallotKey{}, err
	}
	err = s.store.InsertBallotKey(ctx, p.UserID, k, s.k.Now(), since())
	if errors.Is(err, chat.ErrConflict) { // another tab made one meanwhile
		return s.store.BallotKeyOf(ctx, p.UserID, since())
	}
	k.Private = nil
	return k, err
}

// TokenRequest is a member's request for their token, signed by their
// device in the group's epoch.
type TokenRequest struct {
	DeviceID           uuid.UUID
	Generation         int32
	Epoch              int64
	Digest             []byte
	Blinded, Signature []byte
}

// IssueToken signs the caller's blinded message with the poll's key, once
// per member: the same message again gets the same signature, another one
// is ErrConflict. It writes who took a token and nothing else: no time,
// no event, no audit entry before the poll closed.
func (s *Service) IssueToken(ctx context.Context, messageID uuid.UUID, in TokenRequest) ([]byte, error) {
	m, a, err := s.voting(ctx, messageID)
	if err != nil {
		return nil, err
	}
	key, err := s.k.SeatKey(ctx, m.ChannelID, a.Caller.UserID, in.DeviceID)
	if errors.Is(err, chat.ErrNotFound) {
		return nil, fmt.Errorf("%w: deviceId: not your device in this channel's group", chat.ErrInvalidInput)
	}
	if err != nil {
		return nil, err
	}
	r := blind.Request{ChannelID: m.ChannelID, PollID: m.ID, Generation: in.Generation, Epoch: in.Epoch, Digest: in.Digest, Blinded: in.Blinded}
	if r.Check(key, in.Signature) != nil {
		return nil, fmt.Errorf("%w: signature: not your device's over this request", chat.ErrInvalidInput)
	}
	t := chat.BallotToken{
		MessageID: m.ID, UserID: a.Caller.UserID, Generation: in.Generation, Epoch: in.Epoch,
		Digest: in.Digest, Blinded: in.Blinded, Signature: in.Signature,
	}
	var signed []byte
	err = s.k.Admits(ctx, m.ChannelID, in.Epoch, func(ctx context.Context, generation int32) error {
		if generation != in.Generation {
			return chat.ErrStaleEpoch
		}
		return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
			signed, err = s.issue(ctx, tx, a, t)
			return err
		})
	})
	return signed, err
}

// issue notes t and signs its blinded message, in the order of the other
// writes' locks (cast).
func (s *Service) issue(ctx context.Context, tx Store, a chat.Access, t chat.BallotToken) ([]byte, error) {
	if err := stillVoting(ctx, tx, a, t.MessageID); err != nil {
		return nil, err
	}
	p, err := tx.AnonymousPollForUpdate(ctx, t.MessageID)
	switch {
	case err != nil:
		return nil, err
	case p.Closed(s.k.Now()):
		return nil, errClosed
	case !bytes.Equal(p.Digest, t.Digest):
		// Only a device that names another poll than was posted: signed, its
		// request would make every member's device distrust the result.
		return nil, fmt.Errorf("%w: digest: not of the poll as its author posted it", chat.ErrInvalidInput)
	}
	taken, err := tx.BallotTokenOf(ctx, t.MessageID, t.UserID)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		if err := tx.InsertBallotToken(ctx, t); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case !bytes.Equal(taken.Blinded, t.Blinded):
		return nil, fmt.Errorf("%w: you took your token of this poll already", chat.ErrConflict)
	}
	signed, err := blind.Sign(p.Private, t.Blinded)
	if errors.Is(err, blind.ErrInvalid) {
		return nil, fmt.Errorf("%w: blinded: no message for this poll's key", chat.ErrInvalidInput)
	}
	return signed, err
}

// CastAnonymousBallot stores a ballot on its token alone. It asks for no
// caller and records none: whoever calls it must neither log nor trace the
// request (internal/app/unrecorded). The ballot is checked before the
// transaction: one without a token locks nothing a voter or the closing
// waits for.
func (s *Service) CastAnonymousBallot(ctx context.Context, b chat.AnonymousBallot) error {
	if err := s.checkBallot(ctx, b); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		p, err := tx.AnonymousPollForBallot(ctx, b.MessageID)
		switch {
		case errors.Is(err, chat.ErrNotFound):
			return errBallot
		case err != nil:
			return err
		case p.Closed(s.k.Now()):
			return errClosed
		}
		stored, err := tx.CastAnonymousBallot(ctx, b, p.Votes == chat.VotesChangeable)
		if err == nil && !stored {
			err = fmt.Errorf("%w: this token's ballot is in the box already", chat.ErrConflict)
		}
		return err
	})
}

// checkBallot is errBallot for a ballot of no poll, or whose token or
// signature does not verify.
func (s *Service) checkBallot(ctx context.Context, b chat.AnonymousBallot) error {
	p, err := s.store.AnonymousPollOf(ctx, b.MessageID)
	if err == nil {
		err = blind.Ballot{
			ChannelID: p.ChannelID, PollID: b.MessageID, Digest: p.Digest, Key: b.Key, Randomizer: b.Randomizer, Token: b.Token,
			Revision: b.Revision, Nonce: b.Nonce, Ciphertext: b.Ciphertext, Signature: b.Signature,
		}.Check(p.PublicKey)
	}
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, blind.ErrInvalid) {
		return errBallot
	}
	return err
}

// closedAnonymous checks that a reader may list the tokens and ballots of
// the message's anonymous sealed poll: only once it closed, as a list that
// grows would tell when each member voted.
func (s *Service) closedAnonymous(ctx context.Context, messageID uuid.UUID) error {
	p, err := s.readSealed(ctx, messageID)
	switch {
	case err != nil:
		return err
	case p.Ballot != chat.BallotAnonymous:
		return chat.ErrNotFound
	case p.ClosedAt == nil:
		return fmt.Errorf("%w: the poll is open; its lists show once it closed", chat.ErrConflict)
	}
	return nil
}

// BallotTokens lists a page of who took a token of a closed anonymous
// sealed poll, with how many more were erased.
func (s *Service) BallotTokens(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.BallotToken], int, error) {
	if err := s.closedAnonymous(ctx, messageID); err != nil {
		return chat.Page[chat.BallotToken]{}, 0, err
	}
	items, erased, err := s.store.BallotTokensAfter(ctx, messageID, after, limit+1)
	if err != nil {
		return chat.Page[chat.BallotToken]{}, 0, err
	}
	return chat.PageOf(items, limit, func(t chat.BallotToken) uuid.UUID { return t.UserID }), erased, nil
}

// BallotPage is a page of a closed poll's ballots: Next is the key the
// next one starts after, TooFew that fewer than chat.CountsFrom came, of
// which none is listed.
type BallotPage struct {
	Items  []chat.AnonymousBallot
	Next   []byte
	TooFew bool
}

// AnonymousBallots lists a page of a closed anonymous sealed poll's
// ballots after the key after.
func (s *Service) AnonymousBallots(ctx context.Context, messageID uuid.UUID, after []byte, limit int) (BallotPage, error) {
	if err := s.closedAnonymous(ctx, messageID); err != nil {
		return BallotPage{}, err
	}
	items, err := s.store.AnonymousBallotsAfter(ctx, messageID, after, max(limit+1, chat.CountsFrom))
	if err != nil {
		return BallotPage{}, err
	}
	// Closing deleted a box of too few; the first page says so.
	if after == nil && len(items) < chat.CountsFrom {
		return BallotPage{TooFew: true}, nil
	}
	if len(items) > limit {
		return BallotPage{Items: items[:limit], Next: items[limit-1].Key}, nil
	}
	return BallotPage{Items: items}, nil
}

// settleAnonymous closes one anonymous sealed poll whose time came: no
// token is signed after, and its readers hear poll.closed, but for a
// deleted message, whose rows a hold keeps. Who took a token is audited
// after, without when.
func (s *Service) settleAnonymous(ctx context.Context, id uuid.UUID, now time.Time) error {
	var (
		m      chat.Message
		voters []uuid.UUID
	)
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		var err error
		if m, err = tx.MessageForUpdate(ctx, id); err != nil {
			return err
		}
		p, err := tx.AnonymousPollForUpdate(ctx, id)
		if err != nil || p.ClosedAt != nil {
			return err
		}
		if voters, err = tx.CloseAnonymousPoll(ctx, id, now, chat.CountsFrom); err != nil {
			return err
		}
		if m.Deleted() {
			voters = nil
			return nil
		}
		events.Add(chat.MessageEvent(chat.PollClosed, m))
		return nil
	})
	if err == nil {
		Audit(ctx, s.k, m, voters)
	}
	return err
}

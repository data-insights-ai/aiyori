// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"encoding/base64"

	"fmt"
	"time"
	"uuid"
)

// An end-to-end encrypted channel (docs/adr/0006-end-to-end-encryption.md)
// keeps its messages' metadata as every channel does and, as each
// version's text, the MLS PrivateMessage the browser encrypted, in
// standard base64. The server never has the text: Bodies refuses the
// channel, lists show the ciphertext apart from the text
// (MessageView.Ciphertext), and every reader that needs text is off.

// Sealed is a message of an end-to-end encrypted channel as its author's
// browser encrypted it: an MLS PrivateMessage in standard base64 and the
// epoch it was encrypted in (docs/adr/0006-end-to-end-encryption.md).
type Sealed struct {
	Ciphertext string
	Epoch      int64
}

// MaxCiphertext bounds a message's ciphertext in base64 characters, as a
// version's text is bounded (MaxMarkdown): about 29 KiB of MLS message.
const MaxCiphertext = MaxMarkdown

var (
	// ErrEncryptionForbidden: the organization forbids new end-to-end
	// encrypted channels while a legal hold is active (docs/explanation/legal-holds.md). It is
	// an ErrConflict.
	ErrEncryptionForbidden = fmt.Errorf("%w: the organization forbids end-to-end encrypted channels while a legal hold is active", ErrConflict)
	// ErrEncryptionUnavailable: the workspace runs without the encryption
	// module, so no encrypted channel can be created or written.
	ErrEncryptionUnavailable = fmt.Errorf("%w: encrypted: this workspace offers no end-to-end encrypted channels", ErrInvalidInput)
	// ErrEncryptionOff: the workspace's admins have not turned encrypted
	// channels on (identity.Workspace.EncryptedChannels).
	ErrEncryptionOff = fmt.Errorf("%w: encrypted: an admin has not turned on end-to-end encrypted channels in this workspace", ErrForbidden)
	// ErrStaleEpoch: the message was encrypted in an epoch the group has
	// left, or a removed member or device is still in the group; the
	// client processes the group's commits, commits the removal and
	// encrypts again. It is an ErrConflict.
	ErrStaleEpoch = fmt.Errorf("%w: epoch: the group moved on or still holds a removed member; process its commits and encrypt again", ErrConflict)
)

// EncryptionPolicy answers whether the organization forbids new end-to-end
// encrypted channels now; the holds module implements it (docs/explanation/legal-holds.md). Chat
// asks it before it creates one; without it nothing forbids them.
type EncryptionPolicy interface {
	ForbidsEncryptedChannels(ctx context.Context) (bool, error)
}

// Epochs is the MLS delivery service as chat asks it (the encryption
// module): whether a message encrypted in epoch may be posted to the
// channel now. It answers ErrStaleEpoch unless epoch is the group's
// current one and no member removed from the channel, nor a revoked
// device, is left in the group; otherwise it runs then, which stores the
// message, while it holds the group so no commit moves it on meanwhile.
// Without it chat creates and takes no encrypted channel
// (ErrEncryptionUnavailable). then learns the generation the group is in.
type Epochs interface {
	Admits(ctx context.Context, channelID uuid.UUID, epoch int64, then func(ctx context.Context, generation int32) error) error
}

type noPolicy struct{}

func (noPolicy) ForbidsEncryptedChannels(context.Context) (bool, error) { return false, nil }

type noEpochs struct{}

func (noEpochs) Admits(context.Context, uuid.UUID, int64, func(context.Context, int32) error) error {
	return ErrEncryptionUnavailable
}

// SetEncryptionPolicy lets chat ask whether encrypted channels are
// forbidden; internal/app calls it from its table of core ports.
func (s *Service) SetEncryptionPolicy(p EncryptionPolicy) { s.records.policy = p }

// SetEpochs lets chat take encrypted channels and their messages;
// internal/app calls it from its table of core ports.
func (s *Service) SetEpochs(e Epochs) { s.records.epochs = e }

// MayEncrypt is nil when a new end-to-end encrypted channel may be
// created now: the encryption module runs, an admin turned encrypted
// channels on for the workspace, and no legal hold forbids them.
func (k Kernel) MayEncrypt(ctx context.Context) error {
	if _, none := k.s.records.epochs.(noEpochs); none {
		return ErrEncryptionUnavailable
	}
	rules, err := k.Rules(ctx)
	if err != nil {
		return err
	}
	if !rules.EncryptedChannels {
		return ErrEncryptionOff
	}
	forbidden, err := k.s.records.policy.ForbidsEncryptedChannels(ctx)
	if err != nil {
		return fmt.Errorf("ask the legal holds: %w", err)
	}
	if forbidden {
		return ErrEncryptionForbidden
	}
	return nil
}

// Admits asks the delivery service whether a message encrypted in epoch
// may be posted to the channel now, and stores it with then while the
// group cannot move on.
func (k Kernel) Admits(ctx context.Context, channelID uuid.UUID, epoch int64, then func(ctx context.Context, generation int32) error) error {
	return k.s.records.epochs.Admits(ctx, channelID, epoch, then)
}

// CiphertextWritable refuses ciphertext where it does not belong: only an
// end-to-end encrypted channel takes it, and not when archived.
func CiphertextWritable(c Channel) error {
	if !c.Encrypted {
		return fmt.Errorf("%w: ciphertext: only for an end-to-end encrypted channel", ErrInvalidInput)
	}
	if c.Archived() {
		return ErrArchived
	}
	return nil
}

// NormalizeCiphertext checks a message's ciphertext: standard base64 with
// padding, 1 to MaxCiphertext characters. The server reads nothing in it.
func NormalizeCiphertext(raw string) (string, error) { return normalizeCiphertext(raw, MaxCiphertext) }

// NormalizeBallot checks a sealed poll's ballot as NormalizeCiphertext
// does a message, to MaxBallotCiphertext characters.
func NormalizeBallot(raw string) (string, error) {
	return normalizeCiphertext(raw, MaxBallotCiphertext)
}

func normalizeCiphertext(raw string, most int) (string, error) {
	if raw == "" || len(raw) > most {
		return "", fmt.Errorf("%w: ciphertext: 1 to %d characters of base64", ErrInvalidInput, most)
	}
	if _, err := base64.StdEncoding.Strict().DecodeString(raw); err != nil {
		return "", fmt.Errorf("%w: ciphertext: not standard base64", ErrInvalidInput)
	}
	return raw, nil
}

// EditableSealed is Editable for an edit of a message of an end-to-end
// encrypted channel, which takes ciphertext only; as an edit says it
// anew, it needs the right to post there now (mayAct).
func (k Kernel) EditableSealed(ctx context.Context, messageID uuid.UUID) (Message, Access, error) {
	m, a, err := k.s.editableAs(ctx, messageID, CiphertextWritable)
	if err != nil {
		return Message{}, Access{}, err
	}
	return m, a, k.s.mayAct(ctx, a, ActOf(m.ThreadRootID, m.AlsoInChannel))
}

// SealedContentType is the type of every file in an end-to-end encrypted
// channel: the browser encrypted it, so the server sees only bytes and
// never shows one inline.
const SealedContentType = "application/octet-stream"

// SealedFileName is the name the server keeps for every file of an
// encrypted channel; the real one is in the message.
const SealedFileName = "encrypted"

// An anonymous sealed poll (docs/explanation/documents-and-polls.md,
// "Anonymous ballots"; docs/reference/anonymous-ballots.md) is a sealed
// poll whose ballots name nobody: the server signs one token per member
// without seeing it, and takes the ballot with the token on a request
// without a session. It keeps who took a token and, apart from it, the
// ballots; no row joins the two (internal/chat/polls).

// BallotKeyAge is how long a poll may be posted with a key after it was
// made.
const BallotKeyAge = time.Hour

// BallotKey is the RSA key an anonymous sealed poll's tokens are signed
// with: Private in PKCS #8, Public as SubjectPublicKeyInfo.
type BallotKey struct {
	ID              uuid.UUID
	Public, Private []byte
}

// BallotToken is that a member took their token: the request their device
// signed in the group's epoch. It has no time, as its time beside a
// ballot's would name the voter.
type BallotToken struct {
	MessageID          uuid.UUID
	UserID             uuid.UUID
	Generation         int32
	Epoch              int64
	Digest             []byte
	Blinded, Signature []byte
}

// BallotPoll is what the server checks an anonymous ballot against; none
// of it changes. Digest is what the author's device made of the sealed
// poll with a key only the group has: the server cannot read it, and
// members who were shown different polls differ in it.
type BallotPoll struct {
	ChannelID         uuid.UUID
	PublicKey, Digest []byte
}

// SigningPoll is an anonymous poll as it signs tokens: Private is nil once
// it closed.
type SigningPoll struct {
	SealedPoll
	Private, Digest []byte
}

// PostedAnonymousPoll is a new anonymous poll with its author's unused key
// KeyID, made after Since.
type PostedAnonymousPoll struct {
	SealedPoll
	Author, KeyID uuid.UUID
	Since         time.Time
	Digest        []byte
}

// AnonymousBallot is a ballot with its token, under the key made for it.
type AnonymousBallot struct {
	MessageID         uuid.UUID
	Key               []byte
	Randomizer, Token []byte
	Revision          int32
	Nonce, Ciphertext []byte
	Signature         []byte
}

// AnonymousPollStore keeps the anonymous sealed polls beside their
// messages.
type AnonymousPollStore interface {
	// InsertAnonymousPoll stores p with its key; false without that key.
	InsertAnonymousPoll(ctx context.Context, p PostedAnonymousPoll) (bool, error)
}

// SeatKeys names the signature key of a device seated in a channel's MLS
// group, for chat to check a request signed by it; the encryption module
// implements it beside Epochs. ErrNotFound for a device that is not the
// person's or not in the group.
type SeatKeys interface {
	SeatKey(ctx context.Context, channelID, userID, deviceID uuid.UUID) ([]byte, error)
}

type noSeatKeys struct{}

func (noSeatKeys) SeatKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]byte, error) {
	return nil, ErrEncryptionUnavailable
}

// SetSeatKeys lets chat check what devices of an encrypted channel signed;
// internal/app calls it from its table of core ports.
func (s *Service) SetSeatKeys(k SeatKeys) { s.records.seats = k }

// SeatKey is SeatKeys.SeatKey.
func (k Kernel) SeatKey(ctx context.Context, channelID, userID, deviceID uuid.UUID) ([]byte, error) {
	return k.s.records.seats.SeatKey(ctx, channelID, userID, deviceID)
}

// ErrAnonymousPollKept refuses changing the message of an anonymous
// sealed poll: the options and the key its members vote by are in it.
var ErrAnonymousPollKept = fmt.Errorf("%w: an anonymous poll keeps its question, options and key", ErrConflict)

// CheckEditable is ErrAnonymousPollKept for the message of an anonymous
// sealed poll.
func (k Kernel) CheckEditable(ctx context.Context, messageID uuid.UUID) error {
	found, err := k.s.store.SealedPollsOf(ctx, []uuid.UUID{messageID})
	if err != nil {
		return err
	}
	if found[messageID].Ballot == BallotAnonymous {
		return ErrAnonymousPollKept
	}
	return nil
}

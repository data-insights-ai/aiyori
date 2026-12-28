// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: the conversation or message does not exist, or the
	// caller may not see it (the two look the same from outside).
	ErrNotFound = errors.New("chat: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("chat: not allowed")
	// ErrAgentNotAsked: the agent of a workflow step's question
	// (NewMessage.Asks) may not be asked there, and nothing was posted. It
	// is an ErrForbidden.
	ErrAgentNotAsked = fmt.Errorf("%w: the agent may not be asked in this conversation", ErrForbidden)
	// ErrAgentBusy: where a workflow's step asks an agent, another question
	// to it could take the answer; nothing was posted.
	ErrAgentBusy = errors.New("chat: another question to the agent waits there")
	// ErrInvalidInput: a field is malformed; rich returns it too.
	ErrInvalidInput = rich.ErrInvalid
	// ErrNoCall: a plain message's id is not the replyId of an open call of
	// its author there. It is an ErrInvalidInput.
	ErrNoCall = fmt.Errorf("%w: id: with ciphertext, or the replyId of an open call of yours", ErrInvalidInput)
	// ErrNoThread: a thread's first message is gone, deleted or none to
	// reply to. CanPost answers it last: the caller may reply there
	// otherwise. It is an ErrInvalidInput.
	ErrNoThread = fmt.Errorf("%w: threadRootId: not a message of this channel to reply to", ErrInvalidInput)
	// ErrUploadUnavailable: an attachment id is no upload of the caller to
	// the channel that no message holds (deleted, purged or attached). It
	// is an ErrInvalidInput.
	ErrUploadUnavailable = fmt.Errorf("%w: upload unavailable", ErrInvalidInput)
	// ErrConflict: the change clashes with the current state, for example
	// a name that is taken or a post to an archived channel.
	ErrConflict = errors.New("chat: conflict")
	// ErrArchived: the channel is archived. It is an ErrConflict.
	ErrArchived = fmt.Errorf("%w: the channel is archived", ErrConflict)
	// ErrIDTaken: a post's preset id belongs to another message, of another
	// author or channel. It is an ErrConflict.
	ErrIDTaken = fmt.Errorf("%w: id: taken by another message", ErrConflict)
	// ErrEncrypted: the text of an end-to-end encrypted channel is not
	// readable on the server.
	ErrEncrypted = errors.New("chat: the channel is end-to-end encrypted")
	// ErrExpired: the workspace's window for editing or deleting a message
	// has passed.
	ErrExpired = errors.New("chat: too late")
	// ErrTooLarge: an upload exceeds the size limit.
	ErrTooLarge = errors.New("chat: the file is too large")
	// ErrTooSoon: the caller changes something more often than its limit.
	ErrTooSoon = errors.New("chat: too soon")
	// ErrAnswerClosed: the answer is no longer open to its assistant: done,
	// failed or deleted, or not the caller's.
	ErrAnswerClosed = errors.New("chat: the answer is closed")
	// ErrAnswerHeld: the answer is held for the person it is for, who
	// posts its text or keeps it (Answer.HeldFor); its assistant writes
	// none.
	ErrAnswerHeld = errors.New("chat: the answer is held for the person who asked")
	// ErrDeactivated: every other member of the direct conversation is
	// disabled or erased; it stays readable and takes nothing new, as in
	// Mattermost and Slack. It is an ErrConflict.
	ErrDeactivated = fmt.Errorf("%w: the other members of the direct conversation are deactivated; it is read-only", ErrConflict)
)

// Unreadable reports whether err says the caller cannot reach the
// conversation or message: it does not exist for them (ErrNotFound) or
// they may not act there (ErrForbidden). Callers that act for someone
// treat both alike, so neither tells what the other hides.
func Unreadable(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden)
}

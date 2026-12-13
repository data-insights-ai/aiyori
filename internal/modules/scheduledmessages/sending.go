// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The round. Every api instance runs it; the table is the queue,
// and due times are read by the database's clock, so instances whose
// clocks differ still agree on what is due.
//
//   - A message is claimed alone (locked with FOR UPDATE SKIP LOCKED, given the id it
//     will be posted with and a lease), then posted through chat as its
//     author within half the lease, then its outcome stored. Posting is
//     idempotent on that id (chat.NewMessage.ID).
//   - A retry (the claim of a message an earlier attempt held and did not
//     settle) keeps the id. It first asks chat whether that attempt posted
//     (PostedBy): if so the message is sent, whatever its author may do
//     now. Only if not does it rebuild the author and post. An earlier
//     attempt that has not ended (a frozen process) posts the same id, so
//     whichever commits second waits on the id's primary key and finds it
//     posted (chat.postedMeanwhile): a message is posted once although
//     the post and the outcome are two transactions.
//   - The id is a UUIDv7 the api makes at the first claim, as chat makes
//     one for any post; the message's CreatedAt is the time of the post.
//     They differ by the time from the claim to the post: under half the
//     lease, and for a retry up to about a lease plus one interval of the
//     scheduler. A message posted meanwhile by someone else gets a later
//     id, so the scheduled one sorts before it, and a reader who read that
//     later message does not count the scheduled one unread.

// failureIDTaken is never stored: chat found the attempt's id taken by
// another message, so the attempt is dropped and the next claim gives
// the message a new id.
const failureIDTaken Failure = "id_taken"

// SendDue claims and sends up to a batch of due messages, one at a
// time, so each has the whole lease for its own post.
func (s *Service) SendDue(ctx context.Context) (int, error) {
	var errs []error
	n := 0
	for ; n < s.batch && ctx.Err() == nil; n++ {
		m, retry, err := s.store.ClaimScheduled(ctx, s.lease, uuid.NewV7())
		if errors.Is(err, ErrNotFound) {
			break
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("claim a scheduled message: %w", err))
			break
		}
		if err := s.send(ctx, m, retry); err != nil {
			errs = append(errs, fmt.Errorf("send scheduled message %s: %w", m.ID, err))
		}
	}
	return n, errors.Join(errs...)
}

// send posts a claimed message and stores the outcome: a sent message is
// removed, a refused one kept as failed with its reason. The attempt gets
// half the lease, so it ends before another instance may retry it.
func (s *Service) send(ctx context.Context, m Scheduled, retry bool) error {
	attempt, cancel := context.WithTimeout(ctx, s.lease/2)
	failure, err := s.attempt(attempt, m, retry)
	cancel()
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		current, err := tx.ScheduledForUpdate(ctx, m.UserID, m.ID)
		if errors.Is(err, ErrNotFound) || err == nil && current.MessageID != m.MessageID {
			return nil // another instance stored the outcome
		}
		if err != nil {
			return err
		}
		current.MessageID, current.ClaimedUntil = uuid.UUID{}, time.Time{}
		switch failure {
		case failureIDTaken:
			return tx.UpdateScheduled(ctx, current)
		case "":
			events.Add(scheduledEvent(current))
			return tx.DeleteScheduled(ctx, m.ID)
		}
		events.Add(scheduledEvent(current))
		current.State, current.Failure, current.UpdatedAt = StateFailed, failure, s.now()
		return tx.UpdateScheduled(ctx, current)
	})
}

// attempt posts m. A retry first asks chat whether the earlier attempt
// posted it: then it is sent, whatever its author may do now, so a
// message posted before its key was revoked is not marked failed. Else
// it posts under the same id, so an earlier attempt that still commits
// cannot post it a second time.
func (s *Service) attempt(ctx context.Context, m Scheduled, retry bool) (Failure, error) {
	if retry {
		posted, err := s.chat.PostedBy(ctx, m.UserID, m.ChannelID, m.MessageID)
		switch {
		case errors.Is(err, chat.ErrIDTaken):
			return failureIDTaken, nil
		case err != nil:
			return "", err
		case posted:
			return "", nil
		}
	}
	return s.post(ctx, m)
}

// post posts the message as its author, rebuilt as they are now: with
// what the key it was scheduled with may do then, posting (chat:write)
// as its area for admin rights, or as their account for one scheduled in a
// browser. A refusal is the reason it failed; any other error is passing.
func (s *Service) post(ctx context.Context, m Scheduled) (Failure, error) {
	author, failure, err := s.authorOf(ctx, m.UserID, m.KeyID)
	if failure != "" || err != nil {
		return failure, err
	}
	_, err = s.chat.Post(identity.WithPrincipal(ctx, author), m.ChannelID, chat.NewMessage{
		ID: m.MessageID, Markdown: m.Markdown, ThreadRootID: m.ThreadRootID, AlsoInChannel: m.AlsoInChannel, Priority: m.Priority,
		AttachmentIDs: m.AttachmentIDs,
	})
	return postFailure(err)
}

// authorOf rebuilds the account userID as it posts now, with what the key
// keyID may do then (its account for the zero UUID): a refusal is the
// reason it may not, any other error is passing.
func (s *Service) authorOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, Failure, error) {
	author, err := s.accounts.PrincipalOf(ctx, userID, keyID)
	if err == nil {
		author, err = author.Doing(identity.ScopeChatWrite)
	}
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return identity.Principal{}, FailureAccountDisabled, nil
	case errors.Is(err, identity.ErrUnauthenticated), errors.Is(err, identity.ErrForbidden):
		return identity.Principal{}, FailureAccessLost, nil
	case err != nil:
		return identity.Principal{}, "", err
	}
	return author, "", nil
}

// postFailure is why chat refused a post, or the passing error.
func postFailure(err error) (Failure, error) {
	switch {
	case err == nil:
		return "", nil
	case errors.Is(err, chat.ErrIDTaken):
		return failureIDTaken, nil
	case errors.Is(err, chat.ErrArchived):
		return FailureChannelArchived, nil
	case errors.Is(err, chat.ErrDeactivated):
		return FailureRecipientDeactivated, nil
	case errors.Is(err, chat.ErrNotifyAllRefused): // before ErrForbidden, which it wraps
		return FailureNotifyAllRefused, nil
	case errors.Is(err, chat.ErrNotPoster): // before ErrForbidden, which it wraps
		return FailureNotPoster, nil
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrEncrypted):
		return FailureAccessLost, nil
	case errors.Is(err, chat.ErrUploadUnavailable): // before ErrInvalidInput, which it wraps
		return FailureFilesUnavailable, nil
	case errors.Is(err, chat.ErrInvalidInput):
		return FailureThreadUnavailable, nil
	}
	return "", err
}

// RunDue sends the due messages, batch by batch until none is left, and
// returns how many it handled. A message whose send failed for a passing
// reason (the database, a timeout) stays claimed until its lease ends and
// is tried again then.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	var total int
	for ctx.Err() == nil {
		n, err := s.SendDue(ctx)
		total += n
		if err != nil || n < s.batch {
			return total, err
		}
	}
	return total, nil
}

// Round is the module's periodic work in each api instance: the due
// messages (RunDue), then the proposals (SettleProposals,
// DropStaleProposals); it returns how many it handled.
func (s *Service) Round(ctx context.Context) (int, error) {
	sent, err := s.RunDue(ctx)
	settled, settleErr := s.SettleProposals(ctx)
	dropped, dropErr := s.DropStaleProposals(ctx)
	return sent + settled + dropped, errors.Join(err, settleErr, dropErr)
}

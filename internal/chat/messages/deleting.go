// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Delete removes a message's text for good, every version of it, unless
// a legal hold covers it, which keeps them apart (removeContent); the
// message stays as "deleted" so the conversation keeps its shape. Its
// author, the channel's owners and admins may. The author may after
// leaving a public channel, too: taking one's own text away stays possible.
func (s *Service) Delete(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if err := s.mayDelete(ctx, m, a); err != nil {
		return err
	}
	return s.remove(ctx, m, a)
}

// Remove deletes the message something of a module lived by, which the
// caller may delete by that module's rule and which is gone in the caller's
// transaction (chat.Attached).
func (s *Service) Remove(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	return s.remove(ctx, m, a)
}

// remove is Delete once the caller may.
func (s *Service) remove(ctx context.Context, m chat.Message, a chat.Access) error {
	messageID := m.ID
	if err := s.k.CheckAttached(ctx, messageID); err != nil {
		return err
	}
	// The lock waits for an edit in flight, so its version is committed
	// and deleted too, and no edit starts after the delete.
	deleted := false
	var voters []uuid.UUID
	err := s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		locked, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil || locked.Deleted() {
			return err
		}
		deleted = true
		events.Add(chat.MessageEvent(chat.MessageDeleted, locked))
		if voters, err = s.removeContent(ctx, tx, messageID, a.Caller.UserID); err != nil {
			return err
		}
		// A deleted message keeps no pin: it would count toward MaxPins.
		if unpinned, err := tx.DeletePin(ctx, messageID); err != nil {
			return err
		} else if unpinned {
			events.Add(chat.MessageEvent(chat.MessageUnpinned, locked))
		}
		// Its files go with it: unreadable at once, purged soon after.
		if err := tx.MarkMessageAttachmentsDeleted(ctx, messageID, s.k.Now()); err != nil {
			return err
		}
		// Its notifications lead nowhere now: notify marks them read.
		if err := tx.Notify(ctx, notify.Gone{MessageID: messageID, ChannelID: locked.ChannelID}); err != nil {
			return err
		}
		return tx.MarkDeleted(ctx, messageID, s.k.Now())
	})
	if err == nil && deleted { // its files with it (A.8.10)
		s.k.Record(ctx, a.Caller, audit.MessageDeleted, "messages/"+messageID.String(), map[string]string{"channelId": m.ChannelID.String()})
		polls.Audit(ctx, s.k, m, voters)
	}
	return err
}

// mayDelete: nobody deletes a system line; owners and admins moderate at
// any time; an author deletes within the workspace's delete window.
func (s *Service) mayDelete(ctx context.Context, m chat.Message, a chat.Access) error {
	if m.System != nil { // a record of a change, which history keeps
		return chat.ErrSystemMessage
	}
	if a.Owner() || a.Admin() {
		return nil
	}
	if m.AuthorID != a.Caller.UserID {
		return chat.ErrForbidden
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return err
	}
	return s.k.InWindow("deleted", rules.DeleteWindowMinutes, m)
}

// removeContent deletes a message's versions and what it carried besides
// its files (forms.DeleteParts). A message a legal hold covers is kept
// for the hold first: its versions and files, and its reactions,
// acknowledgements and answers, which leave the chat's tables
// (KeepDeleted), so the chat answers about it as about any deleted
// message and the hold's export still has it. Its form stays until the
// hold is released. An open anonymous poll kept so is sealed as at its
// closing; it returns its voters, whom the caller audits after the commit.
func (s *Service) removeContent(ctx context.Context, tx chat.Store, messageID, by uuid.UUID) ([]uuid.UUID, error) {
	covered, err := s.k.CoveredNow(ctx, tx, messageID)
	if err != nil {
		return nil, err
	}
	var voters []uuid.UUID
	if covered {
		if voters, err = keepDeleted(ctx, tx, messageID, by, s.k.Now()); err != nil {
			return nil, err
		}
	}
	if err := tx.DeleteVersions(ctx, messageID); err != nil || covered {
		return voters, err
	}
	return nil, forms.DeleteParts(ctx, tx, messageID)
}

// keepDeleted keeps the deleted message for a hold (KeepDeleted) and
// returns the voters of the open anonymous poll it sealed, if it is one.
func keepDeleted(ctx context.Context, tx chat.Store, messageID, by uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	ids := []uuid.UUID{messageID}
	found, err := tx.PollsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	var voters []uuid.UUID
	// The store that keeps anonymous polls seals them (polls.BallotBox);
	// KeepDeleted seals again, which changes nothing.
	sealer, ok := tx.(interface {
		SealPoll(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error)
	})
	if p := found[messageID]; ok && p.Anonymous() && p.ClosedAt == nil {
		if voters, err = sealer.SealPoll(ctx, messageID); err != nil {
			return nil, err
		}
	}
	return voters, tx.KeepDeleted(ctx, messageID, by, at)
}

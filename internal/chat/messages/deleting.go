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

// threadPage is how many replies Remove reads at once.
const threadPage = 200

// Remove deletes the message something of a module lived by with every
// reply of its thread, which the caller may delete by that module's rule
// and which is gone in the caller's transaction (chat.Attached).
func (s *Service) Remove(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if err := s.k.CheckAttached(ctx, messageID); err != nil {
		return err
	}
	var gone []removed
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		// The message first: its lock keeps new replies waiting.
		if err := s.removeEach(ctx, tx, events, a, &gone, m.ID); err != nil {
			return err
		}
		for before := uuid.Max(); ; {
			page, err := tx.RepliesOf(ctx, messageID, before, threadPage, nil)
			if err != nil {
				return err
			}
			for _, reply := range page {
				if err := s.removeEach(ctx, tx, events, a, &gone, reply.ID); err != nil {
					return err
				}
				before = reply.ID
			}
			if len(page) < threadPage {
				return nil
			}
		}
	})
	if err == nil {
		s.auditRemoved(ctx, a, gone)
	}
	return err
}

// remove is Delete once the caller may.
func (s *Service) remove(ctx context.Context, m chat.Message, a chat.Access) error {
	if err := s.k.CheckAttached(ctx, m.ID); err != nil {
		return err
	}
	var gone []removed
	err := s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		return s.removeEach(ctx, tx, events, a, &gone, m.ID)
	})
	if err == nil {
		s.auditRemoved(ctx, a, gone)
	}
	return err
}

// removed is a message a transaction deleted, with the voters of the open
// anonymous poll it sealed for a hold.
type removed struct {
	message chat.Message
	voters  []uuid.UUID
}

// auditRemoved records what a committed transaction deleted, each message
// with its files (A.8.10).
func (s *Service) auditRemoved(ctx context.Context, a chat.Access, gone []removed) {
	for _, r := range gone {
		s.k.Record(ctx, a.Caller, audit.MessageDeleted, "messages/"+r.message.ID.String(), map[string]string{"channelId": r.message.ChannelID.String()})
		polls.Audit(ctx, s.k, r.message, r.voters)
	}
}

// removeEach deletes one message in tx and adds it to gone, unless it is
// deleted already.
func (s *Service) removeEach(ctx context.Context, tx chat.Store, events *chat.Events, a chat.Access, gone *[]removed, messageID uuid.UUID) error {
	// The lock waits for an edit in flight, so its version is committed
	// and deleted too, and no edit starts after the delete.
	locked, err := tx.MessageForUpdate(ctx, messageID)
	if err != nil || locked.Deleted() {
		return err
	}
	events.Add(chat.MessageEvent(chat.MessageDeleted, locked))
	voters, err := s.removeContent(ctx, tx, messageID, a.Caller.UserID)
	if err != nil {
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
	*gone = append(*gone, removed{locked, voters})
	return tx.MarkDeleted(ctx, messageID, s.k.Now())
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

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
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
	// The lock waits for an edit in flight, so its version is committed
	// and deleted too, and no edit starts after the delete.
	deleted := false
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		locked, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil || locked.Deleted() {
			return err
		}
		deleted = true
		events.Add(chat.MessageEvent(chat.MessageDeleted, locked))
		if err := s.removeContent(ctx, tx, messageID, a.Caller.UserID); err != nil {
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
// hold is released.
func (s *Service) removeContent(ctx context.Context, tx chat.Store, messageID, by uuid.UUID) error {
	covered, err := s.k.CoveredNow(ctx, tx, messageID)
	if err != nil {
		return err
	}
	if covered {
		if err := tx.KeepDeleted(ctx, messageID, by, s.k.Now()); err != nil {
			return err
		}
	}
	if err := tx.DeleteVersions(ctx, messageID); err != nil || covered {
		return err
	}
	return forms.DeleteParts(ctx, tx, messageID)
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// VisitorStore is what erasing a demo visitor needs of the store.
type VisitorStore interface {
	// VisitorMessages returns up to limit of the visitor's messages and
	// the assistants' answers to it (answer_for) and those that show a
	// command it typed, with their channels, by
	// id behind after, leaving out those whose thread held covers in any
	// message; in InTx, it locks those it returns.
	VisitorMessages(ctx context.Context, visitorID uuid.UUID, held chat.Held, after uuid.UUID, limit int) ([]ExpiredRoot, error)
	// DeleteReactionsBy removes a person's reactions but those on a message
	// held covers.
	DeleteReactionsBy(ctx context.Context, userID uuid.UUID, held chat.Held) error
	// DeleteAcknowledgementsBy removes a person's acknowledgements but
	// those of a message held covers.
	DeleteAcknowledgementsBy(ctx context.Context, userID uuid.UUID, held chat.Held) error
	// ReleaseUploadsBy marks a person's files no message holds deleted at
	// at, for the purge.
	ReleaseUploadsBy(ctx context.Context, uploaderID uuid.UUID, at time.Time) error
	// ChannelsCreatedBy lists the channels, not direct ones, a person created.
	ChannelsCreatedBy(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// VisitorTrace lists, with their channels, the messages a visitor's
	// erasure removes in every channel: its own, the answers to it, those
	// that show a command it typed and the threads they start, but those held keeps, as VisitorMessages.
	VisitorTrace(ctx context.Context, visitorID uuid.UUID, held chat.Held) ([]ExpiredRoot, error)
	// ForgetMember removes a person's memberships and sidebar and returns
	// the channels it was a member of; what held keeps stays.
	ForgetMember(ctx context.Context, userID uuid.UUID, held chat.Held) ([]uuid.UUID, error)
}

// VisitorTrace is what a demo visitor's erasure will remove in chat, for
// the modules that keep something hanging on it: the messages it
// removes, the channels they are in, and the channels the visitor
// created, which go whole.
type VisitorTrace struct {
	Messages, Touched, Created []uuid.UUID
}

// VisitorTrace reads it before EraseVisitor runs, leaving out what a hold
// keeps: the parts that erase by it (channel entries, summaries) keep
// what EraseVisitor keeps. It checks no caller.
func (s *Service) VisitorTrace(ctx context.Context, visitorID uuid.UUID) (VisitorTrace, error) {
	held, err := s.k.Held(ctx)
	if err != nil {
		return VisitorTrace{}, err
	}
	messages, err := s.store.VisitorTrace(ctx, visitorID, held)
	if err != nil {
		return VisitorTrace{}, err
	}
	var t VisitorTrace
	if t.Created, err = s.store.ChannelsCreatedBy(ctx, visitorID); err != nil {
		return VisitorTrace{}, err
	}
	t.Touched = slices.Clone(t.Created)
	for _, m := range messages {
		t.Messages = append(t.Messages, m.ID)
		if !slices.Contains(t.Touched, m.ChannelID) {
			t.Touched = append(t.Touched, m.ChannelID)
		}
	}
	return t, nil
}

// EraseVisitor removes everything of a demo visitor (DEMO_MODE) that
// EraseMember keeps for a workspace's people: its messages with their
// threads, files and reactions, the assistants' answers to it, its
// reactions elsewhere, its unsent files, memberships and sidebar (the
// emoji module erases the custom emoji it added). A channel it created
// loses its messages and is archived under a neutral name, so nothing the
// visitor wrote stays, the name included. The message of a document that
// is still there stays with it: the documents module removed those that go
// (module.Personal.Traces). Each channel touched is told
// (messages.expired, channel.updated). What a legal hold covers stays, as
// in every removal (docs/explanation/legal-holds.md): each step asks the holds in its own
// transaction under their lock (Kernel.HeldNow). It may run again; it
// checks no caller.
func (s *Service) EraseVisitor(ctx context.Context, visitorID uuid.UUID) error {
	if err := s.EraseMember(ctx, visitorID, nil); err != nil {
		return err
	}
	for after := (uuid.UUID{}); ; {
		chosen, err := s.eraseVisitorBatch(ctx, visitorID, after)
		if err != nil {
			return err
		}
		if len(chosen) == 0 {
			break
		}
		after = chosen[len(chosen)-1].ID
	}
	channels, err := s.store.ChannelsCreatedBy(ctx, visitorID)
	if err != nil {
		return err
	}
	for _, id := range channels {
		if err := s.retireChannel(ctx, id); err != nil {
			return err
		}
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.DeleteReactionsBy(ctx, visitorID, held); err != nil {
			return err
		}
		if err := tx.DeleteAcknowledgementsBy(ctx, visitorID, held); err != nil {
			return err
		}
		if err := tx.ReleaseUploadsBy(ctx, visitorID, s.k.Now()); err != nil {
			return err
		}
		left, err := tx.ForgetMember(ctx, visitorID, held)
		for _, channelID := range left {
			// The relay also ends the visitor's subscription.
			ev := chat.ChannelEvent(chat.MemberRemoved, channelID)
			ev.UserID = visitorID
			events.Add(ev)
		}
		return err
	})
}

// eraseVisitorBatch deletes one batch of the visitor's messages with their
// threads, chosen in its transaction under the holds' lock, and returns
// those it chose: none ends the loop.
func (s *Service) eraseVisitorBatch(ctx context.Context, visitorID, after uuid.UUID) ([]ExpiredRoot, error) {
	var chosen []ExpiredRoot
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		if chosen, err = tx.VisitorMessages(ctx, visitorID, held, after, expireBatch); err != nil {
			return err
		}
		_, err = s.deleteUnattached(ctx, tx, chosen)
		return err
	})
	return chosen, err
}

// retireChannel empties a visitor's channel and archives it under a name
// made of its id.
func (s *Service) retireChannel(ctx context.Context, id uuid.UUID) error {
	if _, err := s.ExpireMessages(ctx, Expiry{Before: s.k.Now().Add(time.Minute), Channel: id}); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		c, err := tx.ChannelForUpdate(ctx, id)
		if err != nil {
			return err
		}
		c.Name, c.Topic, c.Description, c.Default = "gone-"+id.String()[:8], "", "", false
		if c.ArchivedAt == nil {
			c.ArchivedAt = new(s.k.Now())
		}
		if err := tx.UpdateChannel(ctx, c); err != nil {
			return err
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, id))
		return nil
	})
}

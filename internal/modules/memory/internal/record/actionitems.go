// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// change applies mutate to an entry as a person who may post in its
// channel, and keeps an action item's owner told and reminded: a new
// reminder is set before the change commits and the one it replaces is
// dropped after, so a failure leaves the owner reminded of what holds.
// An entry changed by someone else meanwhile is ErrConflict.
func (s *Service) change(ctx context.Context, id uuid.UUID, mutate func(identity.Principal, memory.Entry) (memory.Entry, error)) (memory.Entry, error) {
	p, err := s.Person(ctx)
	if err != nil {
		return memory.Entry{}, err
	}
	read, err := s.keeper(ctx, id)
	if err != nil {
		return memory.Entry{}, err
	}
	next, err := mutate(p, read)
	if err != nil {
		return memory.Entry{}, err
	}
	next, remind, set, err := s.handed(ctx, read, next)
	if err != nil {
		return memory.Entry{}, err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		e, err := tx.EntryForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !e.UpdatedAt.Equal(read.UpdatedAt) {
			return fmt.Errorf("%w: the entry changed meanwhile; read it again", memory.ErrConflict)
		}
		if err := tellOwner(ctx, tx, p.UserID, read, next); err != nil {
			return err
		}
		events.Add(memory.EntryEvent(next))
		return tx.UpdateEntry(ctx, next)
	})
	if err != nil {
		if set {
			s.DropReminder(ctx, next)
		}
		return memory.Entry{}, err
	}
	if remind {
		s.DropReminder(ctx, read)
	}
	return next, nil
}

// assigns reports whether a change gives an action item to someone: it
// is confirmed, reopened, or gets a new owner or date while it reminds;
// or asks a confirmed question of someone new.
// Closing it or editing its text checks nobody, so an item whose owner
// was erased or left the channel can still be settled.
func assigns(before, after memory.Entry) bool {
	if after.Kind == memory.KindQuestion && after.State == memory.StateConfirmed && !after.Closed() && after.OwnerID != (uuid.UUID{}) {
		return before.State != memory.StateConfirmed || before.OwnerID != after.OwnerID
	}
	if after.Kind != memory.KindActionItem || after.State != memory.StateConfirmed || after.Closed() {
		return false
	}
	return before.State != memory.StateConfirmed || before.Closed() || before.OwnerID != after.OwnerID || !before.DueAt.Equal(after.DueAt)
}

// reminding is what a change does to the owner's reminder: remind says
// the old one goes, set that a new one is set. A due date that passed
// cannot be reminded again: the same owner keeps the reminder they have,
// a new owner gets none.
func (s *Service) reminding(before, after memory.Entry) (remind, set bool) {
	remind = remindChanged(before, after)
	if !remind || !reminded(after) || after.DueAt.After(s.Now()) {
		return remind, remind && reminded(after)
	}
	if sameAssignment(before, after) {
		return false, false
	}
	return true, false
}

// sameAssignment reports whether after reminds the same owner of the same
// date as before, which reminds already.
func sameAssignment(before, after memory.Entry) bool {
	return reminded(before) && reminded(after) && before.OwnerID == after.OwnerID && before.DueAt.Equal(after.DueAt)
}

// assignable checks a confirmed action item: it has an owner, who reads
// its channel now, and a due date; and the person a confirmed question is
// asked, if it names one, who reads its channel too.
func (s *Service) assignable(ctx context.Context, e memory.Entry) error {
	if e.State != memory.StateConfirmed || e.Kind == memory.KindDecision || (e.Kind == memory.KindQuestion && e.OwnerID == (uuid.UUID{})) {
		return nil
	}
	if e.Kind == memory.KindActionItem && (e.OwnerID == (uuid.UUID{}) || e.DueAt.IsZero()) {
		return fmt.Errorf("%w: ownerId and dueAt: a confirmed action item needs both", memory.ErrInvalidInput)
	}
	owner, err := s.Accounts.PrincipalOf(ctx, e.OwnerID, uuid.UUID{})
	if err == nil {
		_, err = s.Chat.Channel(identity.WithPrincipal(ctx, owner), e.ChannelID)
	}
	if err != nil {
		return fmt.Errorf("%w: ownerId: a person who reads this channel", memory.ErrInvalidInput)
	}
	return nil
}

// remindChanged reports whether the owner's reminder must change: the
// item begins or ends to remind, or its owner, date or text changed.
func remindChanged(before, after memory.Entry) bool {
	if reminded(before) != reminded(after) {
		return true
	}
	return reminded(after) && (before.OwnerID != after.OwnerID || !before.DueAt.Equal(after.DueAt) || before.Text != after.Text)
}

// remind sets e's owner's reminder of it.
func (s *Service) remind(ctx context.Context, e memory.Entry) (memory.Entry, error) {
	r, err := s.Reminders.RemindOf(ctx, e.OwnerID, reminders.NewReminder{MessageID: e.MessageID, Text: e.Text, RemindAt: e.DueAt})
	if err != nil {
		return memory.Entry{}, err
	}
	e.ReminderID = r.ID
	return e, nil
}

// SourceActionItem is the notification that a channel's confirmed action
// item is the person's to do, about it (SubjectActionItem): it stays
// unread until the item is done, changed or deleted, which sends a Gone,
// and outlives the item's message.
const SourceActionItem notify.Source = "actionItem"

// SubjectActionItem is the kind of a notification's subject that is an
// action item.
const SubjectActionItem = "actionItem"

// givenLine is what the push of an action item says.
var givenLine = notify.Line{
	"en": "An action item for you in {place}",
	"de": "Eine Aufgabe für Sie in {place}",
	"es": "Una tarea para usted en {place}",
}

// tellOwner asks notify, in the change's transaction, to put an action
// item into its owner's inbox once it reminds them, again for a new owner
// or date, and to mark that notification read once it no longer holds.
// The person who acted is named, unless they are the owner, who would
// not be told then.
func tellOwner(ctx context.Context, tx memory.Store, actor uuid.UUID, before, after memory.Entry) error {
	was, is := reminded(before), reminded(after)
	same := was && is && requestID(before) == requestID(after)
	if was && !same {
		if err := tx.Notify(ctx, notify.Gone{UserID: before.OwnerID, RequestID: requestID(before), ChannelID: before.ChannelID}); err != nil {
			return err
		}
	}
	if !is || same {
		return nil
	}
	r := notify.Request{
		ID: requestID(after), ChannelID: after.ChannelID, MessageID: after.MessageID,
		Recipients: []notify.Recipient{{UserID: after.OwnerID, Source: SourceActionItem}},
		Subject:    notify.Subject{Kind: SubjectActionItem, ID: after.ID}, Line: givenLine,
	}
	if actor != after.OwnerID {
		r.ActorID = actor
	}
	return tx.Notify(ctx, r)
}

// requestID is the notification request of an action item for its owner
// and date, so each owner hears of it once per date.
func requestID(e memory.Entry) uuid.UUID {
	return notify.DerivedID(e.ID, "actionItem "+e.DueAt.UTC().Format(time.RFC3339), e.OwnerID)
}

// handed checks whom a change gives next to (assigns) and sets the owner's
// new reminder: remind says the old one goes after the change commits,
// set that next carries a new one, which goes should the change fail.
func (s *Service) handed(ctx context.Context, read, next memory.Entry) (out memory.Entry, remind, set bool, err error) {
	if assigns(read, next) {
		if err := s.assignable(ctx, next); err != nil {
			return memory.Entry{}, false, false, err
		}
	}
	remind, set = s.reminding(read, next)
	if !set {
		if remind {
			next.ReminderID = uuid.UUID{}
		}
		return next, remind, false, nil
	}
	reminded, err := s.remind(ctx, next)
	switch {
	case err == nil:
		return reminded, true, true, nil
	case sameAssignment(read, next):
		// A new text the owner may no longer be reminded of (they left
		// the channel): the reminder they have stays.
		return next, false, false, nil
	}
	return memory.Entry{}, false, false, err
}

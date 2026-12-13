// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The round. Every api instance runs it; the table is the queue, and due
// times are read by the database's clock, so instances whose clocks
// differ still agree on what is due. Reminders fall due in one
// transaction: the rows are locked with FOR UPDATE SKIP LOCKED, marked
// due and their events and notification requests written to the outbox,
// so each is delivered once, by one instance.

// RunDue marks the due reminders due, batch by batch until none is left,
// and returns how many it marked.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	var total int
	for ctx.Err() == nil {
		n, err := s.deliverReminders(ctx)
		total += n
		if err != nil || n < s.batch {
			return total, err
		}
	}
	return total, nil
}

// deliverReminders marks a batch of due reminders due and tells their
// people, in one transaction.
func (s *Service) deliverReminders(ctx context.Context) (int, error) {
	var n int
	err := s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		due, err := tx.MarkRemindersDue(ctx, s.batch)
		if err != nil {
			return err
		}
		for _, r := range due {
			events.add(reminderEvent(ReminderDue, r))
			if err := tx.Notify(ctx, reminderRequest(r)); err != nil {
				return err
			}
		}
		n = len(due)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("deliver reminders: %w", err)
	}
	return n, nil
}

// SourceReminder is the notification of a due reminder, about it
// (SubjectReminder): the person asked for it, so neither mute nor a level
// of nothing holds it back.
const SourceReminder notify.Source = "reminder"

// SubjectReminder is the kind of a notification's subject that is a
// reminder.
const SubjectReminder = "reminder"

// dueLine is what the push of a due reminder says.
var dueLine = notify.Line{
	"en": "A reminder is due",
	"de": "Eine Erinnerung ist fällig",
	"es": "Hay un recordatorio pendiente",
}

// reminderRequest asks notify to tell the reminder's owner, with the
// message it is about. Its id is the reminder's and the time it fell due
// for, so a retried delivery tells them once and a snoozed reminder tells
// them again when it is due again.
func reminderRequest(r Reminder) notify.Request {
	return notify.Request{
		ID: reminderRequestID(r), ChannelID: r.ChannelID, MessageID: r.MessageID,
		Recipients: []notify.Recipient{{UserID: r.UserID, Source: SourceReminder}},
		Subject:    notify.Subject{Kind: SubjectReminder, ID: r.ID}, Line: dueLine, Asked: true, Link: "/reminders",
	}
}

func reminderRequestID(r Reminder) uuid.UUID {
	return notify.DerivedID(r.ID, "reminder "+r.RemindAt.UTC().Format(time.RFC3339Nano), r.UserID)
}

// settled marks read the notification of a due reminder that is done,
// dropped or snoozed, so the bell and the inbox stop showing it; one not
// yet due has none.
func settled(ctx context.Context, tx Store, r Reminder) error {
	if !r.Due() {
		return nil
	}
	return tx.Notify(ctx, notify.Gone{UserID: r.UserID, RequestID: reminderRequestID(r), ChannelID: r.ChannelID})
}

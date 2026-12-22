// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Reminder reminds its person of a message or of a text of their own at
// RemindAt. Once due it stays in their list until they mark it done
// (which removes it) or snooze it (a new time).
type Reminder struct {
	ID     uuid.UUID
	UserID uuid.UUID
	// ChannelID and MessageID name the message it is about; zero for a
	// plain reminder.
	ChannelID uuid.UUID
	MessageID uuid.UUID
	Text      string
	RemindAt  time.Time
	// DueAt is when it fell due; zero while it waits.
	DueAt     time.Time
	CreatedAt time.Time
	// SetBy is the assistant that set it for its person; zero for one
	// they set themselves.
	SetBy uuid.UUID
	// ForItem says a module set it for a channel's action item the person
	// owns (RemindOf): it counts against MaxItemReminders, not
	// MaxReminders.
	ForItem bool
}

// Due reports whether the reminder's time came.
func (r Reminder) Due() bool { return !r.DueAt.IsZero() }

// NewReminder is what a reminder is set with: a message, a text or both.
// ID, when set, makes setting it idempotent: a module that may set the
// same reminder twice (a retried job) fixes its id first, and the person's
// reminder of that id is returned instead of a second one. Zero: a new id.
type NewReminder struct {
	ID        uuid.UUID
	MessageID uuid.UUID
	Text      string
	RemindAt  time.Time
}

// ReminderChange is what an edit changes; nil keeps a field. A new time
// snoozes a due reminder: it waits again.
type ReminderChange struct {
	Text     *string
	RemindAt *time.Time
}

// Remind sets a reminder for the caller, about a message they may read or
// with a text of up to 1000 characters.
func (s *Service) Remind(ctx context.Context, in NewReminder) (Reminder, error) {
	p, err := caller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	if p.Limited() && in.MessageID == (uuid.UUID{}) {
		// A text reminder is in no channel; such a key works only in its own.
		return Reminder{}, fmt.Errorf("%w: a key limited to channels reminds of their messages only", ErrForbidden)
	}
	// A reminder of a message shows which message it is.
	if in.MessageID != (uuid.UUID{}) && !p.Allows(identity.ScopeChatRead) {
		return Reminder{}, fmt.Errorf("%w: the API key needs the scope %s", ErrForbidden, identity.ScopeChatRead)
	}
	return s.remind(ctx, p.UserID, setter{}, in)
}

// RemindFor sets a reminder of the calling assistant for a person: it is
// theirs, as if they set it, and names the assistant (SetBy). A message
// must be one the person may read now. The assistant module names the
// person from the run (who asked), never from the model's words, with
// the API key they asked with (zero for none): it sets the reminder only
// when that key may (ADR 0009). The assistant's own bound counts it too
// (MaxPerAssistant).
func (s *Service) RemindFor(ctx context.Context, person, keyID uuid.UUID, in NewReminder) (Reminder, error) {
	a, err := s.assistantCaller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	p, err := s.accounts.PrincipalOf(ctx, person, keyID)
	if err == nil {
		p, err = p.Doing(identity.ScopeScheduleWrite)
	}
	if identity.Refused(err) {
		return Reminder{}, fmt.Errorf("%w: the person may not sign in, or the key they asked with may not set reminders", ErrForbidden)
	}
	if err != nil {
		return Reminder{}, err
	}
	return s.remind(identity.WithPrincipal(ctx, p), person, setter{id: a.ID, assistant: true}, in)
}

// RemindOf sets a reminder for a person that another module decided on as
// the caller: the memory module reminds the owner of an action item on its
// due date, as the person who confirmed or changed it. It is the owner's,
// as if they set it, about a message they may read now, within their
// bound, and names the caller (SetBy) unless that is the person.
func (s *Service) RemindOf(ctx context.Context, person uuid.UUID, in NewReminder) (Reminder, error) {
	c, err := caller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	p, err := s.accounts.PrincipalOf(ctx, person, uuid.UUID{})
	if identity.Refused(err) {
		return Reminder{}, fmt.Errorf("%w: the person may not sign in", ErrForbidden)
	}
	if err != nil {
		return Reminder{}, err
	}
	by := setter{item: true}
	if c.UserID != person {
		by.id = c.UserID
	}
	return s.remind(identity.WithPrincipal(ctx, p), person, by, in)
}

// RemindFromWorkflow sets a reminder for a person that a workflow's step
// decided on, as the calling workflow's account, which it names (SetBy).
// It is the person's, as if they set it, about a message they may read
// now. It counts toward the person's own MaxReminders and the account's
// MaxPerWorkflow, never toward the action items' bound (RemindOf), which
// a workflow must not use up nor get around. A person's own workflow
// calls it as its person (docs/explanation/workflows.md, "Identity"), who is then the setter,
// also of a reminder for themselves, and whose workflows share the one
// bound.
func (s *Service) RemindFromWorkflow(ctx context.Context, person uuid.UUID, in NewReminder) (Reminder, error) {
	c, err := caller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	p, err := s.accounts.PrincipalOf(ctx, person, uuid.UUID{})
	if identity.Refused(err) {
		return Reminder{}, fmt.Errorf("%w: the person may not sign in", ErrForbidden)
	}
	if err != nil {
		return Reminder{}, err
	}
	return s.remind(identity.WithPrincipal(ctx, p), person, setter{id: c.UserID, workflow: true}, in)
}

// DropReminder removes a person's reminder that another module set with
// RemindOf, once what it reminds of is settled (an action item done,
// changed or deleted). It checks no caller; one already done or gone is
// no error.
func (s *Service) DropReminder(ctx context.Context, userID, id uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		r, err := tx.ReminderForUpdate(ctx, userID, id)
		if err != nil {
			return err
		}
		if err := settled(ctx, tx, r); err != nil {
			return err
		}
		events.add(reminderEvent(RemindersChanged, r))
		return tx.DeleteReminder(ctx, id)
	})
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// setter is who set a reminder for its person: nobody else (zero), an
// assistant, whose own bound counts it too, or a person through another
// module.
type setter struct {
	id        uuid.UUID
	assistant bool
	// item says a module sets it for an action item (RemindOf).
	item bool
	// workflow says a workflow's account sets it (RemindFromWorkflow).
	workflow bool
}

// remind stores a reminder for userID, whose message chat checks as the
// caller in ctx, within the person's bound and an assistant setter's.
func (s *Service) remind(ctx context.Context, userID uuid.UUID, by setter, in NewReminder) (Reminder, error) {
	if in.ID != (uuid.UUID{}) {
		r, err := s.store.Reminder(ctx, userID, in.ID)
		if !errors.Is(err, ErrNotFound) {
			return r, err
		}
	}
	text, err := reminderText(in.Text)
	if err != nil {
		return Reminder{}, err
	}
	if text == "" && in.MessageID == (uuid.UUID{}) {
		return Reminder{}, fmt.Errorf("%w: text or messageId: a reminder needs one", ErrInvalidInput)
	}
	if err := s.when("remindAt", in.RemindAt); err != nil {
		return Reminder{}, err
	}
	r := Reminder{ID: cmp.Or(in.ID, uuid.NewV7()), UserID: userID, Text: text, RemindAt: in.RemindAt, CreatedAt: s.now(), SetBy: by.id, ForItem: by.item}
	if in.MessageID != (uuid.UUID{}) {
		m, err := s.chat.Message(ctx, in.MessageID)
		if err != nil {
			return Reminder{}, err
		}
		r.ChannelID, r.MessageID = m.ChannelID, m.ID
	}
	err = s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		if err := by.within(ctx, tx, userID); err != nil {
			return err
		}
		events.add(reminderEvent(RemindersChanged, r))
		return tx.InsertReminder(ctx, r)
	})
	return r, err
}

// Reminder returns one of the caller's reminders.
func (s *Service) Reminder(ctx context.Context, id uuid.UUID) (Reminder, error) {
	p, err := caller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	r, err := s.store.Reminder(ctx, p.UserID, id)
	if err == nil {
		err = reach(p, r.ChannelID)
	}
	return r, err
}

// ReminderQuery asks for a page of the caller's reminders: the due ones
// or those still waiting when Due is set, else all; after Cursor (empty for
// the first page).
type ReminderQuery struct {
	Due    *bool
	Cursor string
	Limit  int
}

// Reminders lists the caller's reminders by their time, the earliest
// first; a cursor holds to the list it came from, all, due or waiting.
func (s *Service) Reminders(ctx context.Context, q ReminderQuery) (Page, error) {
	list := "reminders"
	if q.Due != nil {
		list += ":due=" + strconv.FormatBool(*q.Due)
	}
	l, limit, err := module.ListingOf(ctx, list, q.Cursor, q.Limit, ErrInvalidInput)
	if err != nil {
		return Page{}, err
	}
	reminders, err := s.store.RemindersOf(ctx, l, q.Due)
	if err != nil {
		return Page{}, err
	}
	return module.KeyPageOf(list, reminders, limit, func(r Reminder) module.Key { return module.Key{At: r.RemindAt, ID: r.ID} }), nil
}

// UpdateReminder changes one of the caller's reminders; a new time
// snoozes it.
func (s *Service) UpdateReminder(ctx context.Context, id uuid.UUID, change ReminderChange) (Reminder, error) {
	p, err := caller(ctx)
	if err != nil {
		return Reminder{}, err
	}
	if change.Text == nil && change.RemindAt == nil {
		return Reminder{}, fmt.Errorf("%w: text or remindAt: a change changes at least one", ErrInvalidInput)
	}
	if change.RemindAt != nil {
		if err := s.when("remindAt", *change.RemindAt); err != nil {
			return Reminder{}, err
		}
	}
	var r Reminder
	err = s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		if r, err = tx.ReminderForUpdate(ctx, p.UserID, id); err != nil {
			return err
		}
		if err := reach(p, r.ChannelID); err != nil {
			return err
		}
		if change.RemindAt != nil {
			if err := settled(ctx, tx, r); err != nil {
				return err
			}
		}
		if r, err = applyReminderChange(r, change); err != nil {
			return err
		}
		events.add(reminderEvent(RemindersChanged, r))
		return tx.UpdateReminder(ctx, r)
	})
	return r, err
}

// CompleteReminder marks one of the caller's reminders done, or drops one
// that is not yet due: either way it is removed.
func (s *Service) CompleteReminder(ctx context.Context, id uuid.UUID) error {
	p, err := caller(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		r, err := tx.ReminderForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := reach(p, r.ChannelID); err != nil {
			return err
		}
		if err := settled(ctx, tx, r); err != nil {
			return err
		}
		events.add(reminderEvent(RemindersChanged, r))
		return tx.DeleteReminder(ctx, id)
	})
}

// applyReminderChange is r with change; a new time makes it wait again.
func applyReminderChange(r Reminder, change ReminderChange) (Reminder, error) {
	if change.Text != nil {
		text, err := reminderText(*change.Text)
		if err != nil {
			return Reminder{}, err
		}
		if text == "" && r.MessageID == (uuid.UUID{}) {
			return Reminder{}, fmt.Errorf("%w: text: a reminder without a message needs one", ErrInvalidInput)
		}
		r.Text = text
	}
	if change.RemindAt != nil {
		r.RemindAt, r.DueAt = *change.RemindAt, time.Time{}
	}
	return r, nil
}

func reminderText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if utf8.RuneCountInString(text) > maxReminderText || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: text: at most %d characters", ErrInvalidInput, maxReminderText)
	}
	return text, nil
}

// within refuses one more reminder past the bound of who sets it: an
// assistant's or a workflow's (setBounds), an action item's
// (MaxItemReminders) or the person's own (MaxReminders).
func (by setter) within(ctx context.Context, tx Store, userID uuid.UUID) error {
	switch {
	case by.assistant:
		return setBounds(ctx, tx, userID, by.id, MaxPerAssistant, "an assistant")
	case by.workflow:
		return setBounds(ctx, tx, userID, by.id, MaxPerWorkflow, "a workflow")
	case by.item:
		if n, err := tx.CountItemReminders(ctx, userID); err != nil || n >= MaxItemReminders {
			return cmp.Or(err, fmt.Errorf("%w: at most %d reminders of action items at once", ErrConflict, MaxItemReminders))
		}
	default:
		if n, err := tx.CountReminders(ctx, userID); err != nil || n >= MaxReminders {
			return cmp.Or(err, fmt.Errorf("%w: at most %d reminders at once", ErrConflict, MaxReminders))
		}
	}
	return nil
}

// setBounds holds a reminder an assistant or a workflow sets to the
// person's MaxReminders and the setter's own bound, limit.
func setBounds(ctx context.Context, tx Store, userID, setterID uuid.UUID, limit int, who string) error {
	if n, err := tx.CountReminders(ctx, userID); err != nil || n >= MaxReminders {
		return cmp.Or(err, fmt.Errorf("%w: at most %d reminders at once", ErrConflict, MaxReminders))
	}
	if n, err := tx.CountRemindersSetBy(ctx, setterID); err != nil || n >= limit {
		return cmp.Or(err, fmt.Errorf("%w: %s keeps at most %d pending reminders", ErrConflict, who, limit))
	}
	return nil
}

// assistantCaller is the calling assistant: RemindFor is an assistant's
// run's, never a person's (who has their own reminders).
func (s *Service) assistantCaller(ctx context.Context) (identity.User, error) {
	p, err := caller(ctx)
	if err != nil {
		return identity.User{}, err
	}
	account, err := s.accounts.AssistantAccount(ctx, p.UserID)
	if err != nil {
		return identity.User{}, fmt.Errorf("%w: only an assistant sets this", ErrForbidden)
	}
	return account, nil
}

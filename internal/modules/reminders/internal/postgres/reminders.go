// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/postgres/gen"
)

// InsertReminder implements reminders.Store.
func (s *Store) InsertReminder(ctx context.Context, r reminders.Reminder) error {
	return s.q(ctx).InsertReminder(ctx, gen.InsertReminderParams{
		ID: r.ID, UserID: r.UserID, ChannelID: idPtr(r.ChannelID), MessageID: idPtr(r.MessageID),
		Text: r.Text, RemindAt: r.RemindAt, CreatedAt: r.CreatedAt, SetBy: idPtr(r.SetBy), ForItem: r.ForItem,
	})
}

// Reminder implements reminders.Store.
func (s *Store) Reminder(ctx context.Context, userID, id uuid.UUID) (reminders.Reminder, error) {
	row, err := s.q(ctx).Reminder(ctx, gen.ReminderParams{UserID: userID, ID: id})
	return toReminder(row), mapErr(err)
}

// ReminderForUpdate implements reminders.Store.
func (s *Store) ReminderForUpdate(ctx context.Context, userID, id uuid.UUID) (reminders.Reminder, error) {
	row, err := s.q(ctx).ReminderForUpdate(ctx, gen.ReminderForUpdateParams{UserID: userID, ID: id})
	return toReminder(row), mapErr(err)
}

// UpdateReminder implements reminders.Store.
func (s *Store) UpdateReminder(ctx context.Context, r reminders.Reminder) error {
	return one(s.q(ctx).UpdateReminder(ctx, gen.UpdateReminderParams{ID: r.ID, Text: r.Text, RemindAt: r.RemindAt, DueAt: timePtr(r.DueAt)}))
}

// DeleteReminder implements reminders.Store.
func (s *Store) DeleteReminder(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteReminder(ctx, id)
}

// RemindersOf implements reminders.Store.
func (s *Store) RemindersOf(ctx context.Context, l module.Listing, due *bool) ([]reminders.Reminder, error) {
	k := keyOf(l)
	params := gen.RemindersOfParams{UserID: l.UserID, Channels: l.Channels, Continues: k.continues, AfterAt: k.at, AfterID: k.id, RowLimit: limit32(l.Limit)}
	if due != nil {
		params.Due = pgtype.Bool{Bool: *due, Valid: true}
	}
	rows, err := s.q(ctx).RemindersOf(ctx, params)
	return toReminders(rows), err
}

// CountItemReminders implements reminders.Store.
func (s *Store) CountItemReminders(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountItemReminders(ctx, userID)
	return int(n), err
}

// CountReminders implements reminders.Store.
func (s *Store) CountReminders(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountReminders(ctx, userID)
	return int(n), err
}

// MarkRemindersDue implements reminders.Store.
func (s *Store) MarkRemindersDue(ctx context.Context, limit int) ([]reminders.Reminder, error) {
	rows, err := s.q(ctx).MarkRemindersDue(ctx, limit32(limit))
	return toReminders(rows), err
}

func toReminders(rows []gen.RemindersReminder) []reminders.Reminder {
	out := make([]reminders.Reminder, len(rows))
	for i, r := range rows {
		out[i] = toReminder(r)
	}
	return out
}

func toReminder(r gen.RemindersReminder) reminders.Reminder {
	return reminders.Reminder{
		ID: r.ID, UserID: r.UserID, ChannelID: maybe.Value(r.ChannelID), MessageID: maybe.Value(r.MessageID), Text: r.Text,
		RemindAt: r.RemindAt, DueAt: maybe.Value(r.DueAt), CreatedAt: r.CreatedAt, SetBy: maybe.Value(r.SetBy), ForItem: r.ForItem,
	}
}

// CountRemindersSetBy implements reminders.Store.
func (s *Store) CountRemindersSetBy(ctx context.Context, assistantID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountRemindersSetBy(ctx, &assistantID)
	return int(n), err
}

// CountDue implements reminders.Store.
func (s *Store) CountDue(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountDueReminders(ctx, gen.CountDueRemindersParams{UserID: userID, Channels: channels})
	return int(n), err
}

// AllOf implements reminders.Store.
func (s *Store) AllOf(ctx context.Context, userID uuid.UUID) ([]reminders.Reminder, error) {
	rows, err := s.q(ctx).AllRemindersOf(ctx, userID)
	return toReminders(rows), err
}

// ErasePerson implements reminders.Store.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteRemindersOf(ctx, userID)
}

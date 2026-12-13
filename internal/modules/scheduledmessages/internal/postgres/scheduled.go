// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/postgres/gen"
)

// InsertScheduled implements scheduledmessages.Store.
func (s *Store) InsertScheduled(ctx context.Context, m scheduledmessages.Scheduled) error {
	return s.q(ctx).InsertScheduled(ctx, gen.InsertScheduledParams{
		ID: m.ID, UserID: m.UserID, KeyID: idPtr(m.KeyID), ChannelID: m.ChannelID, ThreadRootID: idPtr(m.ThreadRootID), AlsoInChannel: m.AlsoInChannel,
		Markdown: m.Markdown, SendAt: m.SendAt, State: string(m.State), CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		Priority: priorityLevel(m.Priority), RequestAck: m.Priority.RequestAck, AttachmentIds: nonNil(m.AttachmentIDs),
	})
}

// Scheduled implements scheduledmessages.Store.
func (s *Store) Scheduled(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Scheduled, error) {
	row, err := s.q(ctx).Scheduled(ctx, gen.ScheduledParams{UserID: userID, ID: id})
	return toScheduled(row), mapErr(err)
}

// ScheduledForUpdate implements scheduledmessages.Store.
func (s *Store) ScheduledForUpdate(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Scheduled, error) {
	row, err := s.q(ctx).ScheduledForUpdate(ctx, gen.ScheduledForUpdateParams{UserID: userID, ID: id})
	return toScheduled(row), mapErr(err)
}

// UpdateScheduled implements scheduledmessages.Store.
func (s *Store) UpdateScheduled(ctx context.Context, m scheduledmessages.Scheduled) error {
	var failure *string
	if m.Failure != "" {
		failure = new(string(m.Failure))
	}
	return one(s.q(ctx).UpdateScheduled(ctx, gen.UpdateScheduledParams{
		ID: m.ID, Markdown: m.Markdown, SendAt: m.SendAt, State: string(m.State), Failure: failure,
		MessageID: idPtr(m.MessageID), ClaimedUntil: timePtr(m.ClaimedUntil), UpdatedAt: m.UpdatedAt,
		AttachmentIds: nonNil(m.AttachmentIDs),
	}))
}

// DeleteScheduled implements scheduledmessages.Store.
func (s *Store) DeleteScheduled(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteScheduled(ctx, id)
}

// ScheduledOf implements scheduledmessages.Store.
func (s *Store) ScheduledOf(ctx context.Context, l module.Listing) ([]scheduledmessages.Scheduled, error) {
	k := keyOf(l)
	rows, err := s.q(ctx).ScheduledOf(ctx, gen.ScheduledOfParams{
		UserID: l.UserID, Channels: l.Channels, Continues: k.continues, AfterAt: k.at, AfterID: k.id, RowLimit: limit32(l.Limit),
	})
	return toScheduledList(rows), err
}

// CountScheduled implements scheduledmessages.Store.
func (s *Store) CountScheduled(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountScheduled(ctx, userID)
	return int(n), err
}

// ClaimScheduled implements scheduledmessages.Store.
func (s *Store) ClaimScheduled(ctx context.Context, lease time.Duration, newID uuid.UUID) (scheduledmessages.Scheduled, bool, error) {
	r, err := s.q(ctx).ClaimScheduled(ctx, gen.ClaimScheduledParams{NewID: newID, LeaseSeconds: lease.Seconds()})
	m := toScheduled(gen.ScheduledmessagesMessage{
		ID: r.ID, UserID: r.UserID, KeyID: r.KeyID, ChannelID: r.ChannelID, ThreadRootID: r.ThreadRootID,
		AlsoInChannel: r.AlsoInChannel, Markdown: r.Markdown, SendAt: r.SendAt, State: r.State, Failure: r.Failure,
		MessageID: r.MessageID, ClaimedUntil: r.ClaimedUntil, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Priority: r.Priority, RequestAck: r.RequestAck, AttachmentIds: r.AttachmentIds,
	})
	return m, r.DueRetry, mapErr(err)
}

func toScheduledList(rows []gen.ScheduledmessagesMessage) []scheduledmessages.Scheduled {
	out := make([]scheduledmessages.Scheduled, len(rows))
	for i, r := range rows {
		out[i] = toScheduled(r)
	}
	return out
}

func toScheduled(r gen.ScheduledmessagesMessage) scheduledmessages.Scheduled {
	m := scheduledmessages.Scheduled{
		ID: r.ID, UserID: r.UserID, KeyID: maybe.Value(r.KeyID), ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
		AlsoInChannel: r.AlsoInChannel, Markdown: r.Markdown, SendAt: r.SendAt, State: scheduledmessages.State(r.State),
		MessageID: maybe.Value(r.MessageID), ClaimedUntil: maybe.Value(r.ClaimedUntil), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		AttachmentIDs: r.AttachmentIds,
	}
	if r.Failure != nil {
		m.Failure = scheduledmessages.Failure(*r.Failure)
	}
	if r.Priority != nil {
		m.Priority.Level = chat.PriorityLevel(*r.Priority)
	}
	m.Priority.RequestAck = r.RequestAck
	return m
}

// priorityLevel is the stored level, NULL for standard.
func priorityLevel(p chat.Priority) *string {
	if p.Level == "" {
		return nil
	}
	return new(string(p.Level))
}

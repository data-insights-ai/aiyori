// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// lookback is how far back the digest looks, and a channel's first run.
const lookback = 7 * 24 * time.Hour

// newSince is from when on a run's messages are new: when the last run
// that ended well started, or the whole lookback for the first.
func newSince(j Job, now time.Time) time.Time {
	if j.Since.IsZero() {
		return now.Add(-lookback)
	}
	return j.Since
}

// Reader is what an upkeep reads of chat, as its assistant; Bodies
// refuses an encrypted conversation (ADR 0006).
type Reader interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	reading.ByID
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// material is what a run read before it calls the model.
type material struct {
	messages []chat.MessageView
	entries  []memory.Entry
	people   runs.Roster
}

// conversation is the channel's messages from on, oldest first, those in
// threads too: the newest of the channel and of each thread among them
// that went on since, at most limit in all.
func conversation(ctx context.Context, chats Reader, channelID uuid.UUID, from time.Time, limit int) ([]chat.MessageView, error) {
	page, err := chats.Messages(ctx, channelID, uuid.UUID{}, limit)
	if err != nil {
		return nil, err
	}
	found := slices.Clone(page.Items)
	for _, root := range page.Items {
		if root.Thread.Replies == 0 || root.Thread.LastReplyAt.Before(from) {
			continue
		}
		replies, err := chats.Replies(ctx, root.ID, uuid.UUID{}, limit)
		if err != nil {
			return nil, err
		}
		found = append(found, replies.Items...)
	}
	found = slices.DeleteFunc(runs.WithoutAnswers(found), func(m chat.MessageView) bool { return m.CreatedAt.Before(from) })
	if len(found) > limit {
		found = found[len(found)-limit:]
	}
	return withBodies(ctx, chats, channelID, found)
}

// withBodies gives the messages their text through the port that never
// opens an encrypted one.
func withBodies(ctx context.Context, chats Reader, channelID uuid.UUID, messages []chat.MessageView) ([]chat.MessageView, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(messages))
	for i, m := range messages {
		ids[i] = m.ID
	}
	bodies, err := chats.Bodies(ctx, channelID, ids)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		messages[i].Markdown = bodies[messages[i].ID]
	}
	return slices.DeleteFunc(messages, func(m chat.MessageView) bool { return runs.Said(m) == "" }), nil
}

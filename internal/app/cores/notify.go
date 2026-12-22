// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	notifyhttp "github.com/data-insights-ai/aiyori/internal/notify/httpapi"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Conversations answers notify's questions about conversations with
// chat's core and its channels part, and who is an enabled person with identity's
// (notify.Conversations). Chat's not-found reaches notify as its own.
type Conversations struct {
	Chats    *chat.Service
	Channels *channels.Service
	Reading  *reading.Service
	Accounts interface {
		PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
		Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
		Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	}
}

// unreadPage is how many Conversations one call of MyChannels fetches.
const unreadPage = 200

// Members are the channel's members, whom a notification about it may reach.
func (c Conversations) Members(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := c.Chats.MemberIDs(ctx, channelID)
	return ids, notFound(err)
}

// MemberCount counts the channel's members up to most; notify only needs to
// know whether a channel is past a bound, not its exact size.
func (c Conversations) MemberCount(ctx context.Context, channelID uuid.UUID, most int) (int, error) {
	return c.Chats.MemberCount(ctx, channelID, most)
}

// Text is a message's text for a notification. An end-to-end encrypted
// message has none the server can read: it is reported as absent, not as
// an error, so the notification goes out without a preview.
func (c Conversations) Text(ctx context.Context, channelID, messageID uuid.UUID) (string, bool, error) {
	texts, err := c.Chats.Bodies(ctx, channelID, []uuid.UUID{messageID})
	if errors.Is(err, chat.ErrEncrypted) {
		return "", false, nil
	}
	text, ok := texts[messageID]
	return text, ok, notFound(err)
}

// Readable tells whether userID may read the channel, so a notification
// never leaks a channel its recipient lost access to.
func (c Conversations) Readable(ctx context.Context, userID, channelID uuid.UUID) error {
	return notFound(c.Chats.Readable(ctx, userID, channelID))
}

// Unread walks the caller's Conversations and keeps those with unread
// messages.
func (c Conversations) Unread(ctx context.Context) ([]notify.Conversation, error) {
	var out []notify.Conversation
	for after := (uuid.UUID{}); ; {
		page, err := c.Channels.MyChannels(ctx, after, unreadPage, nil)
		if err != nil {
			return nil, err
		}
		for _, ch := range page.Items {
			if ch.Unread && !ch.Archived() {
				out = append(out, notify.Conversation{ChannelID: ch.ID, Direct: ch.Kind == chat.KindDirect, Unread: ch.UnreadCount, LastMessageAt: ch.LastActivityAt})
			}
		}
		if page.Next == (uuid.UUID{}) {
			return out, nil
		}
		after = page.Next
	}
}

// UnreadThreads lists the threads the caller follows with unread replies,
// newest reply first, up to max: ids, counts and times only, since the
// inbox refetches them on every invalidation and a person may follow
// thousands.
func (c Conversations) UnreadThreads(ctx context.Context, max int) ([]notify.Thread, error) {
	threads, err := c.Reading.UnreadThreads(ctx, max)
	if err != nil {
		return nil, err
	}
	out := make([]notify.Thread, len(threads))
	for i, t := range threads {
		out[i] = notify.Thread{ChannelID: t.Root.ChannelID, RootID: t.Root.ID, Unread: t.Unread, LastReplyAt: t.LastReplyAt}
	}
	return out, nil
}

// Reachable keeps the enabled people among ids that are members of the
// conversation, in one lookup of the accounts; an assistant or a service
// account reads no notification, so it gets none (docs/explanation/notifications.md). A
// conversation that is gone has no members and so keeps nobody.
func (c Conversations) Reachable(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	members := ids
	if channelID != (uuid.UUID{}) {
		var err error
		if members, err = c.Chats.MembersAmong(ctx, channelID, ids); err != nil {
			return nil, err
		}
	}
	set := make(map[uuid.UUID]struct{}, len(members))
	for _, id := range members {
		set[id] = struct{}{}
	}
	in := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		_, ok := set[id]
		return !ok
	})
	if len(in) == 0 {
		return nil, nil
	}
	return c.Accounts.PeopleOf(ctx, in)
}

// ReadStates tells for each of ids whether they read up to the message,
// so notify skips those who have already seen it.
func (c Conversations) ReadStates(ctx context.Context, channelID, threadRootID, messageID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	read, err := c.Chats.ReadStates(ctx, channelID, threadRootID, messageID, ids)
	return read, notFound(err)
}

// Reactions are the reactions to the messages as the chat shows them, each
// marked when an assistant gave it. A guest learns only of the members of
// the message's conversation, whom it shares that conversation with and so
// may see (docs/explanation/guests.md); whoever left it is left out.
func (c Conversations) Reactions(ctx context.Context, viewerID uuid.UUID, messages []notify.MessageIn) (map[uuid.UUID][]notify.Reaction, error) {
	ids := make([]uuid.UUID, len(messages))
	for i, m := range messages {
		ids[i] = m.MessageID
	}
	all, err := c.Chats.ReactionsTo(ctx, ids)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	var reactors []uuid.UUID
	for _, rs := range all {
		for _, r := range rs {
			reactors = append(reactors, r.UserID)
		}
	}
	slices.SortFunc(reactors, uuid.UUID.Compare)
	reactors = slices.Compact(reactors)
	kinds, err := c.Accounts.Kinds(ctx, reactors)
	if err != nil {
		return nil, err
	}
	guest, err := c.Accounts.Guests(ctx, []uuid.UUID{viewerID})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]notify.Reaction, len(all))
	for _, m := range messages {
		seen := func(uuid.UUID) bool { return true }
		if len(guest) == 1 {
			members, err := c.Chats.MembersAmong(ctx, m.ChannelID, reactors)
			if err != nil {
				return nil, notFound(err)
			}
			seen = func(id uuid.UUID) bool { return slices.Contains(members, id) }
		}
		for _, r := range all[m.MessageID] {
			if seen(r.UserID) {
				out[m.MessageID] = append(out[m.MessageID], notify.Reaction{
					UserID: r.UserID, Emoji: r.Emoji, At: r.CreatedAt, Assistant: kinds[r.UserID] == identity.KindAssistant,
				})
			}
		}
	}
	return out, nil
}

func notFound(err error) error {
	if errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("%w: %w", notify.ErrNotFound, err)
	}
	return err
}

// NotifyHandlers are notify's handlers on its parts.
func NotifyHandlers(parts module.NotifyParts) *notifyhttp.Handlers {
	return notifyhttp.NewHandlers(notifyhttp.Parts{Inbox: parts.Inbox, Preferences: parts.Preferences, Availability: parts.Availability, Waiting: parts.Waiting})
}

// Notify builds the notify core on store, which answers its questions
// about conversations with c, and tells chat who ignores mentions of a
// whole channel (chat.BroadcastIgnorers).
func Notify(store notify.Store, c Conversations, opts ...notify.Option) *notify.Service {
	n := notify.NewService(store, c, opts...)
	c.Chats.SetBroadcastIgnorers(n)
	return n
}

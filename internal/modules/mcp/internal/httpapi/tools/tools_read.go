// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"fmt"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

type readConversationIn struct {
	Conversation string `json:"conversation,omitempty" jsonschema:"#channel or @person or an id; may be left out with around"`
	Limit        int    `json:"limit,omitempty" jsonschema:"min=0,max=100,How many messages; 20 when left out"`
	Cursor       string `json:"cursor,omitempty" jsonschema:"older_cursor of an earlier answer: the messages before those"`
	Unread       bool   `json:"unread,omitempty" jsonschema:"Only the messages after the caller's read position"`
	Around       string `json:"around,omitempty" jsonschema:"A message id: the messages before and after it"`
}

type conversationOut struct {
	Conversation string    `json:"conversation,omitempty"`
	ID           string    `json:"id,omitempty"`
	Messages     []message `json:"messages,omitempty"`
	OlderCursor  string    `json:"older_cursor,omitempty"`
	Note         string    `json:"note,omitempty"`
}

func limitOr(n, fallback int) int {
	if n <= 0 {
		return fallback
	}
	return n
}

func (o *ops) readConversation(ctx context.Context, in readConversationIn) (conversationOut, error) {
	l := newLookup(ctx, o)
	limit := limitOr(in.Limit, 20)
	if in.Around != "" {
		return l.around(in.Conversation, in.Around, limit)
	}
	c, err := l.conversation(in.Conversation, false)
	if err != nil {
		return conversationOut{}, err
	}
	out := conversationOut{Conversation: l.label(c), ID: c.Id.String()}
	args := map[string]any{"channelId": c.Id.String(), "limit": limit}
	if in.Cursor != "" {
		args["cursor"] = in.Cursor
	}
	page, err := fetch[api.MessageList](ctx, o, "listMessages", args)
	if err != nil {
		return conversationOut{}, err
	}
	items := page.Items
	if in.Unread {
		var read string
		if items, read = l.unread(c, items); read == "" {
			out.Note = "no read position: every message counts as unread"
		}
		// The page reached the read position: nothing older is unread.
		if slices.ContainsFunc(page.Items, func(m api.Message) bool { return m.Id.String() == read }) {
			page.NextCursor = nil
		}
	}
	out.Messages, out.OlderCursor = l.oldestFirst(items), maybe.Value(page.NextCursor)
	if out.OlderCursor != "" {
		out.Note = fmt.Sprintf("%d messages shown, newest last; older ones follow with cursor %q", len(items), out.OlderCursor)
	}
	return out, nil
}

// unread cuts a page, newest first, at the caller's read position and
// returns that position ("" when there is none), without system messages.
func (l *lookup) unread(c api.Channel, items []api.Message) ([]api.Message, string) {
	mine, err := l.myChannels()
	if err != nil {
		return withoutSystem(items), ""
	}
	i := slices.IndexFunc(mine, func(m api.Channel) bool { return m.Id == c.Id })
	if i < 0 || mine[i].LastReadId == nil {
		return withoutSystem(items), ""
	}
	read := mine[i].LastReadId.String()
	if j := slices.IndexFunc(items, func(m api.Message) bool { return m.Id.String() == read }); j >= 0 {
		return withoutSystem(items[:j]), read
	}
	return withoutSystem(items), read
}

// around reads the conversation's pages, newest first, until it meets
// the message, then shows limit messages around it.
func (l *lookup) around(ref, id string, limit int) (conversationOut, error) {
	target, err := fetch[api.Message](l.ctx, l.o, "getMessage", map[string]any{"messageId": id})
	if err != nil {
		return conversationOut{}, err
	}
	if target.ThreadRootId != nil && !maybe.Value(target.AlsoInChannel) {
		return conversationOut{}, httpapi.Problem(fmt.Sprintf("%s is a reply in the thread of %s; read_thread shows it", id, target.ThreadRootId))
	}
	if ref == "" {
		ref = target.ChannelId.String()
	}
	c, err := l.conversation(ref, false)
	if err != nil {
		return conversationOut{}, err
	}
	win := window{target: target.Id.String(), half: limit / 2, older: limit - limit/2}
	scanned, cursor := 0, ""
	for range maxMessagePages {
		page, err := fetch[api.MessageList](l.ctx, l.o, "listMessages", map[string]any{"channelId": c.Id.String(), "limit": pageSize, "cursor": cursor})
		if err != nil {
			return conversationOut{}, err
		}
		win.add(page.Items)
		scanned, cursor = scanned+len(page.Items), maybe.Value(page.NextCursor)
		if win.full() || win.found() && cursor == "" {
			return conversationOut{Conversation: l.label(c), ID: c.Id.String(), Messages: l.oldestFirst(win.messages())}, nil
		}
		if cursor == "" {
			break
		}
	}
	return conversationOut{}, httpapi.Problem(fmt.Sprintf("%s is not among the newest %d messages of %s", id, scanned, l.label(c)))
}

// window keeps, of a conversation read newest first, only the half of the
// window newer than the target and, once it is found, the target and
// the older half: a page and the window, however far back it is.
type window struct {
	target      string
	half, older int
	newer, rest []api.Message // rest: the target and older ones
}

func (w *window) add(page []api.Message) {
	for _, m := range page {
		switch {
		case w.found():
			if len(w.rest) < w.older {
				w.rest = append(w.rest, m)
			}
		case m.Id.String() == w.target:
			w.rest = []api.Message{m}
		default:
			w.newer = keepLast(append(w.newer, m), w.half)
		}
	}
}

func (w *window) found() bool { return w.rest != nil }

func (w *window) full() bool { return len(w.rest) == w.older }

func (w *window) messages() []api.Message { return append(w.newer, w.rest...) }

// keepLast keeps the last n items, in place.
func keepLast[T any](items []T, n int) []T {
	if len(items) <= n {
		return items
	}
	copy(items, items[len(items)-n:])
	return items[:n]
}

type readThreadIn struct {
	Message string `json:"message" jsonschema:"required,The thread's first message or any reply in it"`
	Limit   int    `json:"limit,omitempty" jsonschema:"min=0,max=100,How many replies; 20 when left out"`
	Cursor  string `json:"cursor,omitempty" jsonschema:"older_cursor of an earlier answer: the replies before those"`
}

type threadOut struct {
	Conversation string    `json:"conversation,omitempty"`
	Root         *message  `json:"root,omitempty"`
	Replies      []message `json:"replies,omitempty"`
	OlderCursor  string    `json:"older_cursor,omitempty"`
}

func (o *ops) readThread(ctx context.Context, in readThreadIn) (threadOut, error) {
	l := newLookup(ctx, o)
	root, err := fetch[api.Message](ctx, o, "getMessage", map[string]any{"messageId": in.Message})
	if err != nil {
		return threadOut{}, err
	}
	if root.ThreadRootId != nil {
		if root, err = fetch[api.Message](ctx, o, "getMessage", map[string]any{"messageId": root.ThreadRootId.String()}); err != nil {
			return threadOut{}, err
		}
	}
	args := map[string]any{"messageId": root.Id.String(), "limit": limitOr(in.Limit, 20)}
	if in.Cursor != "" {
		args["cursor"] = in.Cursor
	}
	page, err := fetch[api.MessageList](ctx, o, "listReplies", args)
	if err != nil {
		return threadOut{}, err
	}
	out := threadOut{Root: new(l.compact(root)), Replies: l.oldestFirst(page.Items), OlderCursor: maybe.Value(page.NextCursor)}
	if c, err := fetch[api.Channel](ctx, o, "getChannel", map[string]any{"channelId": root.ChannelId.String()}); err == nil {
		out.Conversation = l.label(c)
	}
	return out, nil
}

type listChannelsIn struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"min=0,max=200,How many; 50 when left out"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of an earlier answer"`
}

type channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// HasUnread says messages from others are unread; Unread counts them in
	// a direct conversation alone.
	HasUnread bool   `json:"has_unread,omitzero"`
	Unread    int    `json:"unread,omitzero"`
	Mentions  int    `json:"mentions,omitzero"`
	Member    bool   `json:"member,omitzero"`
	Topic     string `json:"topic,omitempty"`
}

type channelsOut struct {
	Channels   []channel `json:"channels,omitempty"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

func (l *lookup) channel(c api.Channel) channel {
	return channel{ID: c.Id.String(), Name: l.label(c), Kind: string(c.Kind), HasUnread: maybe.Value(c.Unread), Unread: maybe.Value(c.UnreadCount),
		Mentions: maybe.Value(c.MentionCount), Member: c.Role != nil, Topic: c.Topic}
}

func (o *ops) listMyChannels(ctx context.Context, in listChannelsIn) (channelsOut, error) {
	l := newLookup(ctx, o)
	args := map[string]any{"limit": limitOr(in.Limit, 50)}
	if in.Cursor != "" {
		args["cursor"] = in.Cursor
	}
	page, err := fetch[api.ChannelList](ctx, o, "listMyChannels", args)
	if err != nil {
		return channelsOut{}, err
	}
	out := channelsOut{NextCursor: maybe.Value(page.NextCursor)}
	for _, c := range page.Items {
		out.Channels = append(out.Channels, l.channel(c))
	}
	return out, nil
}

// withoutSystem leaves out system messages, which are never unread.
func withoutSystem(items []api.Message) []api.Message {
	return slices.DeleteFunc(slices.Clone(items), func(m api.Message) bool { return m.System != nil })
}

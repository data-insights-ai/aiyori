// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// Bounds of catch_up, so its answer stays small.
const (
	catchUpConversations = 10
	catchUpThreads       = 10
)

type catchUpIn struct {
	PerConversation int `json:"per_conversation,omitempty" jsonschema:"min=0,max=20,The newest unread messages shown per conversation; 5 when left out"`
}

type unreadConversation struct {
	Conversation string `json:"conversation"`
	ID           string `json:"id"`
	// Unread counts a direct conversation's unread messages; a channel's
	// are not counted, its messages show them.
	Unread   int       `json:"unread,omitzero"`
	Mentions int       `json:"mentions,omitzero"`
	Messages []message `json:"messages"`
}

type unreadThread struct {
	Conversation string  `json:"conversation"`
	Root         message `json:"root"`
	Unread       int     `json:"unread"`
}

type catchUpOut struct {
	Conversations []unreadConversation `json:"conversations,omitempty"`
	Threads       []unreadThread       `json:"threads,omitempty"`
	Note          string               `json:"note,omitempty"`
}

// catchUp is what is unread across the caller's conversations and the
// threads they follow; it marks nothing read.
func (o *ops) catchUp(ctx context.Context, in catchUpIn) (catchUpOut, error) {
	l := newLookup(ctx, o)
	per := limitOr(in.PerConversation, 5)
	mine, err := l.myChannels()
	if err != nil {
		return catchUpOut{}, err
	}
	var out catchUpOut
	more := 0
	for _, c := range mine {
		unread := maybe.Value(c.UnreadCount)
		if !maybe.Value(c.Unread) && unread == 0 {
			continue
		}
		if len(out.Conversations) == catchUpConversations {
			more++
			continue
		}
		page, err := fetch[api.MessageList](ctx, o, "listMessages", map[string]any{"channelId": c.Id.String(), "limit": shownOf(unread, per)})
		if err != nil {
			return catchUpOut{}, err
		}
		items, _ := l.unread(c, page.Items)
		out.Conversations = append(out.Conversations, unreadConversation{Conversation: l.label(c), ID: c.Id.String(),
			Unread: unread, Mentions: maybe.Value(c.MentionCount), Messages: l.oldestFirst(items)})
	}
	if err := l.unreadThreads(&out); err != nil {
		return catchUpOut{}, err
	}
	switch {
	case more > 0:
		out.Note = fmt.Sprintf("%d more conversations have unread messages; list_my_channels lists them", more)
	case len(out.Conversations) == 0 && len(out.Threads) == 0:
		out.Note = "nothing unread"
	}
	return out, nil
}

func (l *lookup) unreadThreads(out *catchUpOut) error {
	threads, err := fetch[api.FollowedThreadList](l.ctx, l.o, "listMyThreads", map[string]any{"limit": 50})
	if err != nil {
		return err
	}
	labels := map[string]string{}
	for _, c := range l.channels {
		labels[c.Id.String()] = l.label(c)
	}
	for _, t := range threads.Items {
		if t.UnreadCount == 0 || len(out.Threads) == catchUpThreads {
			continue
		}
		out.Threads = append(out.Threads, unreadThread{Conversation: labels[t.Root.ChannelId.String()], Root: l.compact(t.Root), Unread: t.UnreadCount})
	}
	return nil
}

type findIn struct {
	Query string `json:"query" jsonschema:"required,Part of a name"`
}

type person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
	// Mention is how a message mentions them: <@id>, <@group:id>.
	Mention string `json:"mention"`
	// Handle is a group's, as @backend.
	Handle string `json:"handle,omitempty"`
}

type peopleOut struct {
	People []person `json:"people,omitempty"`
	Note   string   `json:"note,omitempty"`
}

func (o *ops) findPerson(ctx context.Context, in findIn) (peopleOut, error) {
	l := newLookup(ctx, o)
	q := strings.TrimPrefix(strings.TrimSpace(in.Query), "@")
	found, err := l.findPeople(q)
	if err != nil {
		return peopleOut{}, err
	}
	var out peopleOut
	for _, p := range found {
		out.People = append(out.People, person{
			ID: p.Id.String(), Name: p.DisplayName, Kind: string(p.Kind), Title: maybe.Value(p.Title), Mention: "<@" + p.Id.String() + ">",
		})
	}
	lower := strings.ToLower(q)
	for _, g := range l.groups() {
		if strings.HasPrefix(g.Handle, lower) || strings.Contains(strings.ToLower(g.DisplayName), lower) {
			out.People = append(out.People, person{
				ID: g.Id.String(), Name: g.DisplayName, Kind: "group", Handle: "@" + g.Handle, Mention: "<@group:" + g.Id.String() + ">",
			})
		}
	}
	if len(out.People) == 0 {
		out.Note = "nobody found"
	}
	return out, nil
}

// findChannel looks through the caller's channels and the channel directory.
func (o *ops) findChannel(ctx context.Context, in findIn) (channelsOut, error) {
	l := newLookup(ctx, o)
	q := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Query), "#"))
	mine, err := l.myChannels()
	if err != nil {
		return channelsOut{}, err
	}
	var search map[string]any
	if q != "" {
		search = map[string]any{"q": q} // the server narrows the directory
	}
	listed, err := pages[api.Channel](l, "listChannelDirectory", search)
	if err != nil {
		listed = nil // a key that may not list them still finds its own
	}
	var out channelsOut
	seen := map[string]bool{}
	for _, c := range append(mine, listed...) {
		if c.Kind == api.ChannelKindDirect || seen[c.Id.String()] || !strings.Contains(strings.ToLower(maybe.Value(c.Name)), q) {
			continue
		}
		seen[c.Id.String()] = true
		out.Channels = append(out.Channels, l.channel(c))
	}
	return out, nil
}

type searchIn struct {
	Query  string `json:"query" jsonschema:"required,Words and filters such as in:#channel from:@name after:2026-11-01 has:file"`
	Limit  int    `json:"limit,omitempty" jsonschema:"min=0,max=50,How many results; 20 when left out"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of an earlier answer"`
}

type found struct {
	Conversation string  `json:"conversation"`
	Message      message `json:"message"`
}

// foundText is a document or an entry of a conversation's record that a
// search found: the words around the match, and a link to the message it
// came with, when it has one.
type foundText struct {
	Conversation string    `json:"conversation"`
	Kind         string    `json:"kind"`
	ID           string    `json:"id"`
	Title        string    `json:"title,omitempty"`
	Text         string    `json:"text"`
	ChangedAt    time.Time `json:"changed_at"`
	Link         string    `json:"link,omitempty"`
}

// foundTexts are texts with the labels of their conversations; an entry's
// kind is what it is (decision, question, actionItem).
func foundTexts(texts []api.SearchText, labels map[string]string) []foundText {
	var out []foundText
	for _, x := range texts {
		f := foundText{
			Conversation: labels[x.ChannelId.String()], Kind: string(x.Kind), ID: x.Id.String(), Title: maybe.Value(x.Title), ChangedAt: x.At,
		}
		if x.EntryKind != nil {
			f.Kind = string(*x.EntryKind)
		}
		if x.MessageId != nil {
			f.Link = "/messages/" + x.MessageId.String()
		}
		for _, part := range x.Snippet {
			f.Text += part.Text
		}
		out = append(out, f)
	}
	return out
}

type searchOut struct {
	Results    []found     `json:"results,omitempty"`
	Texts      []foundText `json:"texts,omitempty"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

// searchMessages calls searchMessages (CHAT-4); the tool is offered once
// the contract has it.
func (o *ops) searchMessages(ctx context.Context, in searchIn) (searchOut, error) {
	l := newLookup(ctx, o)
	// An assistant reads the best matches first; people get the newest.
	args := map[string]any{"q": in.Query, "sort": "relevance", "limit": limitOr(in.Limit, 20)}
	if in.Cursor != "" {
		args["cursor"] = in.Cursor
	}
	res, err := fetch[struct {
		Items []struct {
			Message api.Message `json:"message"`
		} `json:"items"`
		Texts      []api.SearchText `json:"texts"`
		Channels   []api.Channel    `json:"channels"`
		NextCursor string           `json:"nextCursor"`
	}](ctx, o, "searchMessages", args)
	if err != nil {
		return searchOut{}, err
	}
	labels := map[string]string{}
	for _, c := range res.Channels {
		labels[c.Id.String()] = l.label(c)
	}
	out := searchOut{Texts: foundTexts(res.Texts, labels), NextCursor: res.NextCursor}
	for _, r := range res.Items {
		out.Results = append(out.Results, found{Conversation: labels[r.Message.ChannelId.String()], Message: l.compact(r.Message)})
	}
	return out, nil
}

type workspaceIn struct {
	Query string `json:"query" jsonschema:"required,The question, in words, with filters if any"`
	Limit int    `json:"limit,omitempty" jsonschema:"min=0,max=20,How many messages; 10 when left out"`
}

type cited struct {
	found
	Link string `json:"link"`
}

type workspaceOut struct {
	Results []cited     `json:"results,omitempty"`
	Texts   []foundText `json:"texts,omitempty"`
	// ByMeaning says the question's meaning took part; Problem why not.
	ByMeaning bool   `json:"by_meaning"`
	Problem   string `json:"problem,omitempty"`
}

// searchWorkspace calls searchWorkspace (V2-8); the tool is offered once
// the contract has it.
func (o *ops) searchWorkspace(ctx context.Context, in workspaceIn) (workspaceOut, error) {
	l := newLookup(ctx, o)
	args := map[string]any{"q": in.Query, "limit": limitOr(in.Limit, 10)}
	res, err := fetch[struct {
		Items []struct {
			Message api.Message `json:"message"`
		} `json:"items"`
		Texts     []api.SearchText `json:"texts"`
		Channels  []api.Channel    `json:"channels"`
		ByMeaning bool             `json:"byMeaning"`
		Problem   string           `json:"problem"`
	}](ctx, o, "searchWorkspace", args)
	if err != nil {
		return workspaceOut{}, err
	}
	labels := map[string]string{}
	for _, c := range res.Channels {
		labels[c.Id.String()] = l.label(c)
	}
	out := workspaceOut{Texts: foundTexts(res.Texts, labels), ByMeaning: res.ByMeaning, Problem: res.Problem}
	for _, r := range res.Items {
		out.Results = append(out.Results, cited{
			Conversation: labels[r.Message.ChannelId.String()], Message: l.compact(r.Message), Link: "/messages/" + r.Message.Id.String(),
		})
	}
	return out, nil
}

type handbookIn struct {
	Query string `json:"query" jsonschema:"required,The question, in English words"`
	Limit int    `json:"limit,omitempty" jsonschema:"min=0,max=5,How many sections; 3 when left out"`
}

// handbookOut is searchHandbook's answer as it is: a section's text is
// short and its link the path on this instance.
type handbookOut struct {
	Sections []map[string]any `json:"sections"`
}

// searchHandbook calls searchHandbook (AI-16).
func (o *ops) searchHandbook(ctx context.Context, in handbookIn) (handbookOut, error) {
	args := map[string]any{"q": in.Query, "limit": limitOr(in.Limit, 3)}
	res, err := fetch[struct {
		Items []map[string]any `json:"items"`
	}](ctx, o, "searchHandbook", args)
	if err != nil {
		return handbookOut{}, err
	}
	return handbookOut{Sections: res.Items}, nil
}

// shownOf is how many of a conversation's newest messages catch_up reads:
// per, or fewer when a direct conversation counts fewer unread ones.
func shownOf(unread, per int) int {
	if unread > 0 {
		return min(unread, per)
	}
	return per
}

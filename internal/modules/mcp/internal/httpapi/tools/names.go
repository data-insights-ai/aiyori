// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"net/http"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// Bounds on what one tool call reads, in pages of 200: conversations to
// resolve a name, messages to find one (read_conversation around). With
// the budget of operations (Settings.MaxCalls) they keep a call small.
const (
	pageSize        = 200
	maxChannelPages = 3
	maxMessagePages = 10
)

// lookup resolves names to ids within one tool call, through the API
// with the caller's rights, and keeps what it read for that call.
type lookup struct {
	ctx       context.Context
	o         *ops
	people    map[string]string // id: display name; nil until read
	me        *string
	channels  []api.Channel // the caller's; nil until read
	allGroups []api.Group   // nil until read
}

func newLookup(ctx context.Context, o *ops) *lookup { return &lookup{ctx: ctx, o: o} }

// lookupOps are the operations a lookup may read with, which a tool that
// resolves names declares (httpapi.Offer.May); targetOps add what target
// calls: the thread's message and opening a direct conversation, a write.
var (
	lookupOps = []string{"getMe", "listDirectory", "listGroups", "getChannel", "listChannelDirectory", "listMyChannels"}
	targetOps = slices.Concat(lookupOps, []string{"getMessage", "openDirectChannel"})
)

// self is the caller's id, or "" when the key may not read it.
func (l *lookup) self() string {
	if l.me == nil {
		me, err := fetch[api.User](l.ctx, l.o, "getMe", nil)
		id := ""
		if err == nil {
			id = me.Id.String()
		}
		l.me = &id
	}
	return *l.me
}

// name is a person's display name, or their id when the key may not
// read the directory or the account is not in it.
func (l *lookup) name(id string) string {
	if l.people == nil {
		l.people = map[string]string{}
		if list, err := fetch[api.DirectoryEntryList](l.ctx, l.o, "listDirectory", nil); err == nil {
			for _, p := range list.Items {
				l.people[p.Id.String()] = p.DisplayName
			}
		}
	}
	if n, ok := l.people[id]; ok {
		return n
	}
	return id
}

// myChannels are the conversations the caller is in.
func (l *lookup) myChannels() ([]api.Channel, error) {
	if l.channels != nil {
		return l.channels, nil
	}
	all, err := pages[api.Channel](l, "listMyChannels", nil)
	if err != nil {
		return nil, err
	}
	l.channels = all
	return all, nil
}

// pages reads a listing of conversations to its end, at most
// maxChannelPages pages.
func pages[T any](l *lookup, op string, args map[string]any) ([]T, error) {
	var all []T
	cursor := ""
	for range maxChannelPages {
		a := map[string]any{"limit": pageSize}
		maps.Copy(a, args)
		if cursor != "" {
			a["cursor"] = cursor
		}
		page, err := fetch[struct {
			Items      []T    `json:"items"`
			NextCursor string `json:"nextCursor"`
		}](l.ctx, l.o, op, a)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	return all, nil
}

// label is how a conversation reads: #name, or the people of a direct
// one other than the caller.
func (l *lookup) label(c api.Channel) string {
	if c.Kind != api.ChannelKindDirect {
		return "#" + maybe.Value(c.Name)
	}
	self := l.self()
	var names []string
	for _, id := range ids(maybe.Value(c.DirectMembers)) {
		if id != self {
			names = append(names, "@"+l.name(id))
		}
	}
	if len(names) == 0 {
		return "@" + l.name(self) + " (notes to self)"
	}
	return strings.Join(names, ", ")
}

// conversation resolves "#general", "general", "@ada", a channel id or
// an account id. A person is the direct conversation with them; open
// creates it the first time, otherwise it must exist. open is for
// writing, which resolves exactly: a person by their whole name, a bare
// word only as a channel, so a message never goes where the agent did
// not name.
func (l *lookup) conversation(ref string, open bool) (api.Channel, error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return api.Channel{}, httpapi.Problem("name a conversation: #channel, @person or an id")
	case isID(ref):
		c, err := fetch[api.Channel](l.ctx, l.o, "getChannel", map[string]any{"channelId": ref})
		if !httpapi.IsStatus(err, http.StatusNotFound) {
			return c, err
		}
		return l.direct(ref, ref, open)
	case strings.HasPrefix(ref, "#"):
		return l.channelNamed(ref[1:])
	case strings.HasPrefix(ref, "@"):
		p, err := l.person(ref[1:], open)
		if err != nil {
			return api.Channel{}, err
		}
		return l.direct(p.id, p.name, open)
	}
	c, err := l.channelNamed(ref)
	if err == nil || open {
		if open && err != nil {
			err = httpapi.Problem(err.Error() + "; for a person write @" + ref)
		}
		return c, err
	}
	if p, perr := l.person(ref, false); perr == nil {
		return l.direct(p.id, p.name, open)
	}
	return api.Channel{}, err
}

// direct is the caller's direct conversation with one person.
func (l *lookup) direct(personID, name string, open bool) (api.Channel, error) {
	if open {
		return fetch[api.Channel](l.ctx, l.o, "openDirectChannel", map[string]any{"body": map[string]any{"userIds": []any{personID}}})
	}
	mine, err := l.myChannels()
	if err != nil {
		return api.Channel{}, err
	}
	self := l.self()
	for _, c := range mine {
		members := ids(maybe.Value(c.DirectMembers))
		if c.Kind == api.ChannelKindDirect && len(members) == 2 && slices.Contains(members, personID) && slices.Contains(members, self) {
			return c, nil
		}
	}
	return api.Channel{}, httpapi.Problem(fmt.Sprintf(
		"there is no direct conversation with %s yet, or %s is no channel this key can see; send_message opens one", name, name))
}

// channelNamed is a channel the caller is in or a public one, by its
// name without "#", ignoring case.
func (l *lookup) channelNamed(name string) (api.Channel, error) {
	mine, err := l.myChannels()
	if err != nil {
		return api.Channel{}, err
	}
	match := func(c api.Channel) bool {
		return c.Kind != api.ChannelKindDirect && strings.EqualFold(maybe.Value(c.Name), name)
	}
	found := slices.Collect(filter(mine, match))
	if len(found) == 0 {
		listed, err := pages[api.Channel](l, "listChannelDirectory", map[string]any{"q": name})
		if err != nil && !httpapi.IsStatus(err, http.StatusForbidden) {
			return api.Channel{}, err
		}
		found = slices.Collect(filter(listed, match))
	}
	switch len(found) {
	case 0:
		return api.Channel{}, httpapi.Problem(fmt.Sprintf("no channel #%s that this key can see; find_channel searches by part of a name", name))
	case 1:
		return found[0], nil
	}
	return api.Channel{}, httpapi.Problem(fmt.Sprintf("#%s names %d channels: %s; pass an id", name, len(found), l.list(found)))
}

func (l *lookup) list(channels []api.Channel) string {
	parts := make([]string, len(channels))
	for i, c := range channels {
		parts[i] = l.label(c) + " (" + c.Id.String() + ")"
	}
	return strings.Join(parts, ", ")
}

// who is a person found by name.
type who struct{ id, name string }

// person is one account by its display name, ignoring case: the one
// whose name is exactly it, else, unless exact, the only one the
// directory finds; "me" is the caller. Accounts have no handle, so the
// display name is the name.
func (l *lookup) person(name string, exact bool) (who, error) {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, "me") && l.self() != "" {
		return who{l.self(), l.name(l.self())}, nil
	}
	found, err := l.findPeople(name)
	if err != nil {
		return who{}, err
	}
	if g, ok := l.groupNamed(name); ok && !slices.ContainsFunc(found, func(p api.DirectoryEntry) bool { return strings.EqualFold(p.DisplayName, name) }) {
		return who{}, httpapi.Problem(fmt.Sprintf(
			"@%s is a group (%s), not a person: mention it in a channel's message as <@group:%s>", g.Handle, g.DisplayName, g.Id))
	}
	matches := slices.Collect(filter(found, func(p api.DirectoryEntry) bool { return strings.EqualFold(p.DisplayName, name) }))
	switch {
	case len(matches) == 1:
		return who{matches[0].Id.String(), matches[0].DisplayName}, nil
	case len(matches) == 0 && len(found) == 1 && !exact:
		return who{found[0].Id.String(), found[0].DisplayName}, nil
	case len(found) == 0:
		return who{}, httpapi.Problem(fmt.Sprintf("nobody named @%s; find_person searches by part of a name", name))
	}
	candidates := cmpOr(matches, found)
	parts := make([]string, len(candidates))
	for i, p := range candidates {
		parts[i] = p.DisplayName + " (" + p.Id.String() + ")"
	}
	if len(matches) == 0 && exact {
		return who{}, httpapi.Problem(fmt.Sprintf("nobody is named exactly @%s: %s; pass the whole name or an id", name, strings.Join(parts, ", ")))
	}
	return who{}, httpapi.Problem(fmt.Sprintf("@%s is ambiguous: %s; pass an id", name, strings.Join(parts, ", ")))
}

// findPeople asks the directory; a name too short for its search is
// matched against the whole directory.
func (l *lookup) findPeople(q string) ([]api.DirectoryEntry, error) {
	args := map[string]any{"q": q, "limit": 50}
	if len([]rune(q)) < 2 {
		args = nil
	}
	list, err := fetch[api.DirectoryEntryList](l.ctx, l.o, "listDirectory", args)
	if err != nil {
		return nil, err
	}
	if args == nil {
		return slices.Collect(filter(list.Items, func(p api.DirectoryEntry) bool {
			return strings.HasPrefix(strings.ToLower(p.DisplayName), strings.ToLower(q))
		})), nil
	}
	return list.Items, nil
}

func isID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func cmpOr[T any](a, b []T) []T {
	if len(a) > 0 {
		return a
	}
	return b
}

// ids are uuids as text.
func ids[T fmt.Stringer](list []T) []string {
	out := make([]string, len(list))
	for i, id := range list {
		out[i] = id.String()
	}
	return out
}

// filter yields the items keep holds for.
func filter[T any](items []T, keep func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, item := range items {
			if keep(item) && !yield(item) {
				return
			}
		}
	}
}

// groups are the workspace's groups (@backend), or none when the key may
// not list them.
func (l *lookup) groups() []api.Group {
	if l.allGroups == nil {
		l.allGroups = []api.Group{}
		if list, err := fetch[api.GroupList](l.ctx, l.o, "listGroups", nil); err == nil {
			l.allGroups = list.Items
		}
	}
	return l.allGroups
}

// groupNamed is the group with the handle name, without "@".
func (l *lookup) groupNamed(name string) (api.Group, bool) {
	i := slices.IndexFunc(l.groups(), func(g api.Group) bool { return strings.EqualFold(g.Handle, name) })
	if i < 0 {
		return api.Group{}, false
	}
	return l.groups()[i], true
}

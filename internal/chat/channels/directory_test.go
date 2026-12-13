// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// names pages through the directory as q asks, two at a time, and
// returns their names in the order the pages gave them.
func names(t *testing.T, h *chattest.Stack, ctx context.Context, q channels.DirectoryQuery) []string {
	t.Helper()
	var out []string
	q.Limit = 2
	for range 10 {
		page, err := h.Channels.Directory(ctx, q)
		if err != nil {
			t.Fatalf("directory %+v: %v", q, err)
		}
		for _, c := range page.Items {
			out = append(out, c.Name)
		}
		if page.Next == "" {
			return out
		}
		q.Cursor = page.Next
	}
	t.Fatalf("more than 10 pages for %+v", q)
	return nil
}

func TestDirectorySortAndPage(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	carla, _ := h.Member()
	made := map[string]uuid.UUID{}
	for _, n := range []string{"delta", "alpha", "charlie", "bravo", "echo"} {
		made[n] = h.Channel(ada, n, chat.KindPublic).ID
	}
	h.Channel(ada, "secret", chat.KindPrivate)
	for _, who := range []context.Context{bob, carla} {
		if _, err := h.Channels.Join(who, made["charlie"]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Channels.Join(bob, made["echo"]); err != nil {
		t.Fatal(err)
	}

	cases := map[channels.DirectorySort][]string{
		"":                     {"alpha", "bravo", "charlie", "delta", "echo"},
		channels.SortByName:    {"alpha", "bravo", "charlie", "delta", "echo"},
		channels.SortNewest:    {"echo", "bravo", "charlie", "alpha", "delta"},
		channels.SortByMembers: {"charlie", "echo", "alpha", "bravo", "delta"},
	}
	for sort, want := range cases {
		if got := names(t, h, bob, channels.DirectoryQuery{Sort: sort}); !slices.Equal(got, want) {
			t.Errorf("sort %q: %v, want %v", sort, got, want)
		}
	}
}

func TestDirectorySearchNameAndTopic(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	if _, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "release", Kind: chat.KindPublic}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "ops", Kind: chat.KindPublic, Topic: "Releases and on-call"}); err != nil {
		t.Fatal(err)
	}
	h.Channel(ada, "random", chat.KindPublic)
	if got := names(t, h, ada, channels.DirectoryQuery{Text: "  RELEASE "}); !slices.Equal(got, []string{"ops", "release"}) {
		t.Errorf("search: %v, want ops (by topic) and release (by name)", got)
	}
	if got := names(t, h, ada, channels.DirectoryQuery{Text: "nothing"}); len(got) != 0 {
		t.Errorf("search for nothing: %v", got)
	}
}

func TestDirectoryCarryRoleAndMembers(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	h.Channel(ada, "general", chat.KindPublic)
	page, err := h.Channels.Directory(bob, channels.DirectoryQuery{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("directory: %+v, %v", page.Items, err)
	}
	if c := page.Items[0]; c.Role != "" || c.Members != 1 {
		t.Errorf("for a visitor: role %q, %d members; want none and 1", c.Role, c.Members)
	}
	page, _ = h.Channels.Directory(ada, channels.DirectoryQuery{})
	if c := page.Items[0]; c.Role != chat.RoleOwner {
		t.Errorf("for its owner: role %q", c.Role)
	}
}

func TestDirectoryRefuseABadQuery(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	byName := chat.EncodeKey("name/all/all", "alpha", "0", uuid.NewV7().String())
	for _, q := range []channels.DirectoryQuery{
		{Sort: "size"}, {Text: strings.Repeat("a", 81)},
		{Cursor: "not base64!"}, {Cursor: chat.EncodeKey("name/all/all", "alpha")},
		{Cursor: byName, Sort: channels.SortNewest}, // made for another order
		{Cursor: byName, Show: channels.ShowJoined}, // made for other channels
		{Cursor: byName, Type: channels.TypePrivate},
		{Show: "archived"}, {Type: "direct"},
		{Show: "mine"},
		{Cursor: chat.EncodeKey("members/all/all", "a", "-1", uuid.NewV7().String()), Sort: channels.SortByMembers},
		// Text PostgreSQL refuses, and a name no channel can have.
		{Text: "al\xffpha"}, {Text: "al\x00pha"},
		{Cursor: chat.EncodeKey("name/all/all", "al\xffpha", "0", uuid.NewV7().String())},
		{Cursor: chat.EncodeKey("name/all/all", "al\x00pha", "0", uuid.NewV7().String())},
		{Cursor: chat.EncodeKey("name/all/all", "Alpha Beta", "0", uuid.NewV7().String())},
	} {
		if _, err := h.Channels.Directory(ada, q); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want chat.ErrInvalidInput", q, err)
		}
	}
}

// A cursor carries a key and names no channel: another channel's id, a
// private one's here, is no cursor at all, so it cannot tell where that
// channel's name sorts or how many it has.
func TestDirectoryCursorNamesNoChannel(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	h.Channel(ada, "alpha", chat.KindPublic)
	secret := h.Channel(ada, "middle-secret", chat.KindPrivate)
	h.Channel(ada, "zulu", chat.KindPublic)
	for _, cursor := range []string{secret.ID.String(), chat.EncodeKey(secret.ID.String())} {
		if _, err := h.Channels.Directory(bob, channels.DirectoryQuery{Cursor: cursor}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("the private channel's id %q as a cursor: %v, want chat.ErrInvalidInput", cursor, err)
		}
	}
}

func TestDirectoryFiltersByTypeAndMembership(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	for _, n := range []string{"alpha", "bravo", "charlie"} {
		h.Channel(ada, n, chat.KindPublic)
	}
	for _, n := range []string{"delta", "papa"} {
		archive(t, h, ada, h.Channel(ada, n, chat.KindPublic).ID)
	}
	for _, n := range []string{"oscar", "quebec"} {
		c := h.Channel(ada, n, chat.KindPrivate)
		if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
			t.Fatal(err)
		}
		if n == "quebec" {
			archive(t, h, ada, c.ID)
		}
	}
	archive(t, h, ada, h.Channel(ada, "romeo", chat.KindPrivate).ID)
	h.Channel(ada, "sierra", chat.KindPrivate)
	join(t, h, bob, "bravo")
	cases := []struct {
		typ  channels.DirectoryType
		show channels.DirectoryShow
		want []string
	}{
		{"", "", []string{"alpha", "bravo", "charlie", "oscar"}},
		{channels.TypePublic, "", []string{"alpha", "bravo", "charlie"}},
		{channels.TypePrivate, "", []string{"oscar"}},
		{channels.TypeArchived, "", []string{"delta", "papa", "quebec"}},
		{"", channels.ShowJoined, []string{"bravo", "oscar"}},
		{"", channels.ShowNotJoined, []string{"alpha", "charlie"}},
		{channels.TypePrivate, channels.ShowNotJoined, nil},
		{channels.TypeArchived, channels.ShowJoined, []string{"quebec"}},
	}
	for _, c := range cases {
		if got := names(t, h, bob, channels.DirectoryQuery{Type: c.typ, Show: c.show}); !slices.Equal(got, c.want) {
			t.Errorf("type %q, show %q: %v, want %v", c.typ, c.show, got, c.want)
		}
	}
}

// A private channel is listed only to its members: its name never reaches
// anyone else, whichever filter, search, order or page they ask for.
func TestDirectoryListsNoOtherPrivateChannel(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	h.Channel(ada, "general", chat.KindPublic)
	archive(t, h, ada, h.Channel(ada, "secret-old", chat.KindPrivate).ID)
	h.Channel(ada, "secret", chat.KindPrivate)
	for _, typ := range []channels.DirectoryType{"", channels.TypePublic, channels.TypePrivate, channels.TypeArchived} {
		for _, show := range []channels.DirectoryShow{"", channels.ShowJoined, channels.ShowNotJoined} {
			for _, sort := range []channels.DirectorySort{channels.SortByName, channels.SortNewest, channels.SortByMembers} {
				q := channels.DirectoryQuery{Type: typ, Show: show, Sort: sort, Text: "secret"}
				if got := names(t, h, bob, q); len(got) != 0 {
					t.Errorf("%+v lists %v to someone not in them", q, got)
				}
			}
		}
	}
	if got := names(t, h, ada, channels.DirectoryQuery{Type: channels.TypePrivate}); !slices.Equal(got, []string{"secret"}) {
		t.Errorf("its owner's private channels: %v", got)
	}
}

func archive(t *testing.T, h *chattest.Stack, as context.Context, id uuid.UUID) {
	t.Helper()
	if _, err := h.Channels.UpdateChannel(as, id, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
}

// join makes the caller a member of the listed channel called name.
func join(t *testing.T, h *chattest.Stack, as context.Context, name string) {
	t.Helper()
	page := must(h.Channels.Directory(as, channels.DirectoryQuery{}))
	at := slices.IndexFunc(page.Items, func(c channels.ListedChannel) bool { return c.Name == name })
	if at < 0 {
		t.Fatalf("no %s", name)
	}
	if _, err := h.Channels.Join(as, page.Items[at].ID); err != nil {
		t.Fatal(err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

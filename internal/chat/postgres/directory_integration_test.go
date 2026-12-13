// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The directory searched, sorted and paged by the real query, with the
// keyset of each order and a search text that holds LIKE's wildcards.
func TestDirectoryAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, carla := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, carla: true}, membackend.New())
	rooms := channels.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	made := map[string]uuid.UUID{}
	for _, n := range []string{"delta", "alpha", "charlie", "bravo", "echo_100"} {
		c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: n, Kind: chat.KindPublic, Topic: "Topic of " + n})
		if err != nil {
			t.Fatal(err)
		}
		made[n] = c.ID
	}
	for _, j := range []struct{ who, name uuid.UUID }{{bob, made["charlie"]}, {carla, made["charlie"]}, {bob, made["echo_100"]}} {
		if _, err := rooms.Join(as(j.who), j.name); err != nil {
			t.Fatal(err)
		}
	}

	list := func(q channels.DirectoryQuery) []string { return directoryNames(t, rooms, as(bob), q) }
	for sort, want := range map[channels.DirectorySort][]string{
		channels.SortByName:    {"alpha", "bravo", "charlie", "delta", "echo_100"},
		channels.SortNewest:    {"echo_100", "bravo", "charlie", "alpha", "delta"},
		channels.SortByMembers: {"charlie", "echo_100", "alpha", "bravo", "delta"},
	} {
		if got := list(channels.DirectoryQuery{Sort: sort}); !slices.Equal(got, want) {
			t.Errorf("sort %s: %v, want %v", sort, got, want)
		}
	}
	if got := list(channels.DirectoryQuery{Text: "O_1"}); !slices.Equal(got, []string{"echo_100"}) {
		t.Errorf("search with a wildcard: %v, want only echo_100", got)
	}
	if got := list(channels.DirectoryQuery{Text: "TOPIC OF AL"}); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("search by topic: %v", got)
	}
	page, err := rooms.Directory(as(bob), channels.DirectoryQuery{Text: "charlie"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Members != 3 || page.Items[0].Role != chat.RoleMember {
		t.Errorf("charlie for bob: %+v, %v; want 3 members and bob a member", page.Items, err)
	}
	directoryTypesAgainstPostgreSQL(t, rooms, as(ada), as(bob), made["delta"])
}

// directoryNames pages through the directory as q asks, two at a time.
func directoryNames(t *testing.T, service *channels.Service, ctx context.Context, q channels.DirectoryQuery) []string {
	t.Helper()
	var out []string
	q.Limit = 2
	for range 10 {
		page, err := service.Directory(ctx, q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		for _, c := range page.Items {
			out = append(out, c.Name)
		}
		if page.Next == "" {
			break
		}
		q.Cursor = page.Next
	}
	return out
}

// Channels by id through the real query: the caller's private channel and
// a public one, never another's private one or an id of no channel.
func TestChannelsByIDAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	var ids []uuid.UUID
	for _, c := range []struct {
		who  uuid.UUID
		name string
		kind chat.Kind
	}{{ada, "open", chat.KindPublic}, {ada, "adas", chat.KindPrivate}, {bob, "bobs", chat.KindPrivate}} {
		made, err := rooms.CreateChannel(as(c.who), channels.NewChannel{Name: c.name, Kind: c.kind})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, made.ID)
	}
	got, err := rooms.Channels(as(bob), append(ids, uuid.NewV7()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"bobs", "open"}) {
		t.Errorf("bob reads %v, want bobs and open", names)
	}
}

// directoryTypesAgainstPostgreSQL lists bob's private channels, open and
// archived, by type and membership, and never ada's private one bob is not
// in.
func directoryTypesAgainstPostgreSQL(t *testing.T, rooms *channels.Service, asAda, asBob context.Context, delta uuid.UUID) {
	t.Helper()
	bob, _ := identity.PrincipalFrom(asBob)
	for _, n := range []string{"hotel", "india", "juliet"} {
		c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: n, Kind: chat.KindPrivate})
		if err != nil {
			t.Fatal(err)
		}
		if n != "juliet" {
			if _, err := rooms.AddMember(asAda, c.ID, bob.UserID); err != nil {
				t.Fatal(err)
			}
		}
		if n == "india" {
			if _, err := rooms.UpdateChannel(asAda, c.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := rooms.UpdateChannel(asAda, delta, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		q    channels.DirectoryQuery
		want []string
	}{
		{channels.DirectoryQuery{}, []string{"alpha", "bravo", "charlie", "echo_100", "hotel"}},
		{channels.DirectoryQuery{Type: channels.TypePrivate}, []string{"hotel"}},
		{channels.DirectoryQuery{Type: channels.TypePublic, Show: channels.ShowJoined}, []string{"charlie", "echo_100"}},
		{channels.DirectoryQuery{Type: channels.TypeArchived, Sort: channels.SortByMembers}, []string{"india", "delta"}},
		{channels.DirectoryQuery{Type: channels.TypeArchived, Show: channels.ShowNotJoined, Sort: channels.SortNewest}, []string{"delta"}},
		{channels.DirectoryQuery{Text: "juliet"}, nil},
	} {
		if got := directoryNames(t, rooms, asBob, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.q, got, c.want)
		}
	}
}

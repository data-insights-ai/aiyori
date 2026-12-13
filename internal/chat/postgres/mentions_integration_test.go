// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Mentions are stored, replaced by an edit and counted per member against
// the real schema, as the app login.
func TestMentionsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, carol := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, carol: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bob, carol} {
		if _, err := rooms.Join(as(id), c.ID); err != nil {
			t.Fatal(err)
		}
	}
	m, err := posts.Post(as(ada), c.ID, chat.NewMessage{Markdown: "<@" + bob.String() + "> <@" + carol.String() + ">"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Edit(as(ada), m.ID, new("<@"+carol.String()+">")); err != nil {
		t.Fatal(err)
	}
	count := func(id uuid.UUID) int {
		t.Helper()
		mine, err := rooms.MyChannels(as(id), uuid.UUID{}, 0, nil)
		if err != nil || len(mine.Items) != 1 {
			t.Fatalf("channels: %+v, %v", mine.Items, err)
		}
		return mine.Items[0].Mentions + mine.Items[0].Broadcasts
	}
	if got, want := [2]int{count(bob), count(carol)}, [2]int{0, 1}; got != want {
		t.Errorf("mentions of bob and carol %v, want %v", got, want)
	}
	if err := reading.New(service, store).MarkRead(as(carol), c.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := count(carol); got != 0 {
		t.Errorf("after reading: %d", got)
	}
}

// A broadcast is one row that counts for every member but the author, and
// a reply only in its thread counts for nobody, against the real schema.
func TestBroadcastsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Join(as(bob), c.ID); err != nil {
		t.Fatal(err)
	}
	count := func(id uuid.UUID) int {
		t.Helper()
		mine, err := rooms.MyChannels(as(id), uuid.UUID{}, 0, nil)
		if err != nil || len(mine.Items) != 1 {
			t.Fatalf("channels: %+v, %v", mine.Items, err)
		}
		return mine.Items[0].Mentions + mine.Items[0].Broadcasts
	}
	root, err := posts.Post(as(ada), c.ID, chat.NewMessage{Markdown: "<@channel> <@" + bob.String() + ">"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Post(as(ada), c.ID, chat.NewMessage{Markdown: "<@" + bob.String() + ">", ThreadRootID: root.ID}); err != nil {
		t.Fatal(err)
	}
	if got := [2]int{count(ada), count(bob)}; got != [2]int{0, 1} {
		t.Errorf("mentions of ada (author) and bob: %v, want [0 1]: the message once, the thread reply not", got)
	}
	if _, err := posts.Edit(as(ada), root.ID, new("no one")); err != nil {
		t.Fatal(err)
	}
	if got := count(bob); got != 0 {
		t.Errorf("after the edit: %d", got)
	}
	// Bob, no owner, may notify the two members (counted), and his edit
	// reads the broadcast the message has.
	if v, err := service.Channel(as(bob), c.ID); err != nil || !v.NotifyAll {
		t.Errorf("bob in a channel of two: %+v, %v", v.NotifyAll, err)
	}
	here, err := posts.Post(as(bob), c.ID, chat.NewMessage{Markdown: "<@here>"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Edit(as(bob), here.ID, new("still <@here>")); err != nil {
		t.Error(err)
	}
	// For ada the broadcast counts apart from personal mentions.
	mine, err := rooms.MyChannels(as(ada), uuid.UUID{}, 0, nil)
	if err != nil || len(mine.Items) != 1 || mine.Items[0].Mentions != 0 || mine.Items[0].Broadcasts != 1 {
		t.Errorf("ada's counts: %+v, %v; want one broadcast, no personal mention", mine.Items, err)
	}
}

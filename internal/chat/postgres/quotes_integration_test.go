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

// A quote keeps the original's id, author and time; marking unread moves
// the channel's and the thread's read positions back, as the app login.
func TestQuotesAndMarkingUnreadAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asBob, c.ID))(t)
	first := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "one"}))(t)
	second := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "two"}))(t)

	q := must(posts.Quote(asBob, second.ID, messages.QuoteRequest{ChannelID: c.ID, Markdown: "agreed"}))(t)
	got := must(service.Message(asAda, q.ID))(t)
	if got.Quote.MessageID != second.ID || got.Quote.AuthorID != ada || !got.Quote.CreatedAt.Equal(second.CreatedAt) || got.Markdown != "> two\n\nagreed" {
		t.Errorf("quote read back: %+v %q", got.Quote, got.Markdown)
	}
	if plain := must(service.Message(asAda, first.ID))(t); plain.Quote != (chat.Quote{}) {
		t.Errorf("an ordinary message quotes %+v", plain.Quote)
	}

	if err := reading.New(service, store).MarkRead(asBob, c.ID, q.ID); err != nil {
		t.Fatal(err)
	}
	if err := reading.New(service, store).MarkUnread(asBob, second.ID); err != nil {
		t.Fatal(err)
	}
	if v := must(service.Channel(asBob, c.ID))(t); v.LastReadID != first.ID {
		t.Errorf("read position %v, want %v", v.LastReadID, first.ID)
	}
	if err := reading.New(service, store).MarkUnread(asBob, first.ID); err != nil {
		t.Fatal(err)
	}
	// The position goes to the message before it: the line that bob joined,
	// which counts as nothing unread (docs/explanation/system-messages.md).
	if v := must(service.Channel(asBob, c.ID))(t); v.LastReadID == (uuid.UUID{}) || v.LastReadID.Compare(first.ID) >= 0 {
		t.Errorf("read position %v; want the join line before the first message", v.LastReadID)
	}

	r1 := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "r1", ThreadRootID: first.ID}))(t)
	r2 := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "r2", ThreadRootID: first.ID}))(t)
	if err := reading.New(service, store).MarkUnread(asBob, r2.ID); err != nil {
		t.Fatal(err)
	}
	threads := must(reading.New(service, store).MyThreads(asBob, uuid.UUID{}, 0, false))(t)
	if len(threads.Items) != 1 || threads.Items[0].Unread != 1 {
		t.Errorf("bob's threads after marking r2 unread (r1 %v): %+v", r1.ID, threads.Items)
	}
}

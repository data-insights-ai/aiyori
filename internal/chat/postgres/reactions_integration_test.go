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
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Reactions and followed threads against the real schema, as the app login.
func TestReactionsAndThreadReadsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	reacts := reactions.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})

	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Join(asBob, c.ID); err != nil {
		t.Fatal(err)
	}
	root := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "root"}))(t)
	reply := must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID}))(t)

	for _, step := range []struct {
		ctx   context.Context
		emoji string
	}{{asBob, "👍"}, {asAda, "🎉"}, {asAda, "👍"}, {asAda, "👍"}} {
		if err := reacts.React(step.ctx, root.ID, step.emoji); err != nil {
			t.Fatal(err)
		}
	}
	if err := reacts.Unreact(asAda, root.ID, "🎉"); err != nil {
		t.Fatal(err)
	}
	m := must(service.Message(asBob, root.ID))(t)
	if len(m.Reactions) != 1 || m.Reactions[0].Emoji != "👍" || len(m.Reactions[0].UserIDs) != 2 || m.Reactions[0].UserIDs[0] != bob || !m.Reactions[0].Reacted {
		t.Errorf("reactions: %+v", m.Reactions)
	}

	threads := must(reading.New(service, store).MyThreads(asAda, uuid.UUID{}, 0, false))(t)
	if len(threads.Items) != 1 || threads.Items[0].Unread != 1 || threads.Items[0].LastReplyID != reply.ID || threads.Items[0].Root.Markdown != "root" {
		t.Fatalf("ada's threads: %+v", threads.Items)
	}
	if err := reading.New(service, store).MarkThreadRead(asAda, root.ID, reply.ID); err != nil {
		t.Fatal(err)
	}
	if threads := must(reading.New(service, store).MyThreads(asAda, uuid.UUID{}, 0, false))(t); threads.Items[0].Unread != 0 {
		t.Errorf("after reading: %+v", threads.Items[0])
	}
	if threads := must(reading.New(service, store).MyThreads(asBob, uuid.UUID{}, 0, false))(t); len(threads.Items) != 1 || threads.Items[0].Unread != 0 {
		t.Errorf("bob's threads: %+v", threads.Items)
	}

	if err := posts.Delete(asAda, root.ID); err != nil {
		t.Fatal(err)
	}
}

// must fails the test on err and otherwise returns v.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

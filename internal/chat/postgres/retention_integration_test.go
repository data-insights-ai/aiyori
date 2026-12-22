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
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An expired message that a kept one quotes or forwards goes: the quotes
// lose their link and keep the words, author and time.
func TestAnExpiredMessageQuotedByAKeptOneGoesInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store,
		chattest.Accounts{ada: true, bob: true}, membackend.New(), chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	kept := records.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	general := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	other := must(rooms.CreateChannel(asBob, channels.NewChannel{Name: "other", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asBob, general.ID))(t)
	old := must(posts.Post(asAda, general.ID, chat.NewMessage{Markdown: "old words"}))(t)
	cut := now.Add(time.Hour)
	now = now.Add(24 * time.Hour)
	reply := must(posts.Quote(asBob, old.ID, messages.QuoteRequest{ChannelID: general.ID, Markdown: "still true"}))(t)
	forward := must(posts.Quote(asBob, old.ID, messages.QuoteRequest{ChannelID: other.ID}))(t)

	// The old message and the line that bob joined, which retention treats
	// as any message of its author (docs/explanation/system-messages.md).
	if n, err := kept.ExpireMessages(t.Context(), records.Expiry{Before: cut}); err != nil || n != 2 {
		t.Fatalf("expired %d, %v", n, err)
	}
	for _, id := range []uuid.UUID{reply.ID, forward.ID} {
		got := must(service.Message(asBob, id))(t)
		if got.Quote.MessageID != (uuid.UUID{}) || got.Quote.AuthorID != ada || !got.Quote.CreatedAt.Equal(old.CreatedAt) || got.Markdown == "" {
			t.Errorf("kept quote %+v %q", got.Quote, got.Markdown)
		}
	}
	if _, err := service.Message(asAda, old.ID); err == nil {
		t.Error("the expired message is still there")
	}
}

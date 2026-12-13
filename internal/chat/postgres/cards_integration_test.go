// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A message of cards alone is indexed when posted; a delete clears its
// cards and its index row, a hold keeps them; retention and a visitor's
// erasure remove such a message, its index row first.
func TestCardsOnlyMessagesLeaveTheIndexInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, visitor := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	holds := &chattest.HeldNow{}
	clock := chat.WithClock(func() time.Time { now = now.Add(time.Second); return now })
	service := chat.NewService(store, chattest.Accounts{ada: true, visitor: true}, membackend.New(), clock)
	service.SetHolds(holds)
	rooms, posts, kept := channels.New(service, store), messages.New(service, store), records.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asVisitor := identity.WithPrincipal(context.Background(), identity.Principal{UserID: visitor, Role: identity.RoleMember})
	deploys := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "deploys", Kind: chat.KindPublic}))(t)
	held := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "held", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asVisitor, deploys.ID))(t)
	cards := chat.NewMessage{Cards: []rich.Card{{Title: "Pipeline green", Fields: []rich.CardField{{Title: "Branch", Value: "main"}}}}}
	post := func(as context.Context, channelID uuid.UUID) chat.MessageView {
		return must(posts.Post(as, channelID, cards))(t)
	}
	indexed := func(id uuid.UUID) bool { return indexedIn(t, pool, id) }

	deleted, inHold := post(asAda, deploys.ID), post(asAda, held.ID)
	if !indexed(deleted.ID) || !indexed(inHold.ID) {
		t.Fatal("a message of cards alone is not indexed")
	}
	holds.Now = chat.Held{{Channels: []uuid.UUID{held.ID}}}
	for _, m := range []chat.MessageView{deleted, inHold} {
		deleteCards(t, pool, store, func() error { return posts.Delete(asAda, m.ID) }, m.ID)
	}
	deletions := must(store.HeldDeletions(t.Context(), []uuid.UUID{inHold.ID}))(t)
	if d := deletions[inHold.ID]; len(d.Cards) != 1 || d.Cards[0].Title != "Pipeline green" {
		t.Errorf("the hold kept %+v", d)
	}

	holds.Now = nil
	expiring, visitors := post(asAda, deploys.ID), post(asVisitor, deploys.ID)
	if err := kept.EraseVisitor(t.Context(), visitor); err != nil {
		t.Fatalf("erasing a visitor with a message of cards alone: %v", err)
	}
	if _, err := kept.ExpireMessages(t.Context(), records.Expiry{Before: now.Add(time.Hour), Channel: deploys.ID}); err != nil {
		t.Fatalf("retention over a message of cards alone: %v", err)
	}
	for _, id := range []uuid.UUID{expiring.ID, visitors.ID} {
		if indexed(id) {
			t.Errorf("a removed message stays in the index")
		}
	}
}

// indexedIn reports whether the message has its row in the search index.
func indexedIn(t *testing.T, pool *pgxbackend.Pool, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM chat.message_search WHERE message_id = $1", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// deleteCards deletes the message and checks that it left the index and
// kept no cards.
func deleteCards(t *testing.T, pool *pgxbackend.Pool, store *postgres.Store, del func() error, id uuid.UUID) {
	t.Helper()
	if err := del(); err != nil {
		t.Fatal(err)
	}
	if indexedIn(t, pool, id) {
		t.Errorf("a deleted message stays in the index")
	}
	if stored := must(store.MessageByID(t.Context(), id))(t); stored.Cards != nil {
		t.Errorf("a deleted message keeps its cards: %+v", stored.Cards)
	}
}

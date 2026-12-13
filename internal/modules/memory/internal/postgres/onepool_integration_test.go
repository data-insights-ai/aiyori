// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Forgetting a deleted message and the retention ask chat which messages
// a hold keeps inside the module's transaction, under chat.HoldsLock: on
// a pool of one connection, whose guard refuses a second one inside a
// transaction, chat's question joins it and both finish.
func TestForgettingAndExpiryAskChatOnAPoolOfOne(t *testing.T) {
	_, name := testdb.New(t)
	pool := testdb.Connect(t, testdb.Server()+" dbname="+name+" user=aiyori_app pool_max_conns=1")
	// A wedged pool waits for ever; the deadline turns it into a failure.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chatStore := testdb.ChatStore(pool)
	chats := chat.NewService(chatStore, chattest.Accounts{}, membackend.New())
	// A hold in force, so chat asks its store rather than answering none.
	chats.SetHolds(&chattest.HeldNow{Now: chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{uuid.NewV7()}}}})
	service := memory.NewService(s, nil, nil, nil, memory.WithHolds(records.New(chats, chatStore).HeldAmong))

	at := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Microsecond)
	entry := func() memory.Entry {
		return memory.Entry{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Kind: memory.KindDecision, State: memory.StateProposed, Text: "Ship it",
			MessageID: uuid.NewV7(), MessageAt: at, CreatedAt: at, UpdatedAt: at}
	}
	forgotten, expiring := entry(), entry()
	for _, e := range []memory.Entry{forgotten, expiring} {
		if err := s.InsertEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.ForgetMessage(ctx, forgotten.MessageID); err != nil {
		t.Fatal(err)
	}
	if n, err := service.Expire(ctx, memory.Expiry{Before: time.Now()}); err != nil || n != 1 {
		t.Fatalf("expired %d, %v; want the entry not forgotten", n, err)
	}
}

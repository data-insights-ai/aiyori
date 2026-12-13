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
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Removing summaries and workspace files asks chat about the legal holds
// inside the removal's transaction, under chat.HoldsLock: on a pool of
// one connection, whose guard refuses a second one inside a transaction,
// chat's questions join it and the removals finish.
func TestRemovalsAskChatAboutHoldsOnAPoolOfOne(t *testing.T) {
	_, name := testdb.New(t)
	pool := testdb.Connect(t, testdb.Server()+" dbname="+name+" user=aiyori_app pool_max_conns=1")
	// A wedged pool waits for ever; the deadline turns it into a failure.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	chatStore := testdb.ChatStore(pool)
	chats := chat.NewService(chatStore, chattest.Accounts{}, membackend.New())
	// A custodian's hold: chat reads the custodian's direct channels from
	// its store, and which messages the hold keeps.
	chats.SetHolds(&chattest.HeldNow{Now: chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{uuid.NewV7()}}}})
	held := records.New(chats, chatStore)

	sums := postgres.NewSummaries(pool, held.HeldAmong)
	st := summaryStores{api: sums, store: postgres.NewStore(pool)}
	s := st.summaryOf(t, uuid.NewV7(), uuid.NewV7())
	// The work role writes summaries.
	if _, err := postgres.NewSummaries(testdb.Pool(t, name, "aiyori_work"), nil).SaveSummary(ctx, s, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if n, err := sums.ExpireSummaries(ctx, records.Expiry{Before: summarized.Add(time.Hour)}); err != nil || n != 1 {
		t.Fatalf("expired %d summaries, %v", n, err)
	}

	w := postgres.NewWorkspaces(pool, held.HeldScope)
	long := time.Now().Add(-48 * time.Hour)
	id, err := w.Open(ctx, workfiles.Conversation{ChannelID: uuid.NewV7()}, long)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Change(ctx, id, func([]workfiles.Stored) (workfiles.Change, error) {
		return workfiles.Change{Put: []workfiles.Stored{{Path: "a", Size: 1, Blob: "a", WrittenBy: uuid.NewV7(), UpdatedAt: long}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if blobs, err := w.ExpireFiles(ctx, records.Expiry{Before: time.Now()}); err != nil || len(blobs) != 1 {
		t.Fatalf("expired %v, %v", blobs, err)
	}
}

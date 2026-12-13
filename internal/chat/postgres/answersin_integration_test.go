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
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An assistant answers in a direct conversation it is no member of while
// its answer for a member is open (chat.Access.Answering): AnswersIn says
// so until the answer closes.
func TestAnswersInHoldsWhileTheAnswerIsOpen(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := channels.New(chats, store).OpenDirect(ctx, []uuid.UUID{bob})
	if err != nil {
		t.Fatal(err)
	}
	asked := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: ada, CreatedAt: time.Now()}
	reply := chat.Message{
		ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: bot, CreatedAt: time.Now(), ThreadRootID: asked.ID,
		Answer: chat.Answer{State: chat.AnswerQueued, For: ada, To: asked.ID},
	}
	for _, m := range []chat.Message{asked, reply} {
		if err := store.InsertMessage(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	if in, err := store.AnswersIn(t.Context(), c.ID, bot); err != nil || !in {
		t.Errorf("open answer: %v, %v", in, err)
	}
	if err := store.SetAnswer(t.Context(), reply.ID, chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if in, err := store.AnswersIn(t.Context(), c.ID, bot); err != nil || in {
		t.Errorf("closed answer: %v, %v", in, err)
	}
}

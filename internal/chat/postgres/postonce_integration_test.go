// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"sync"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Two posts of one id at once, one still in its transaction when the
// other inserts: the second waits on the primary key, and when the first
// commits it finds the message posted. One message, no error; the
// scheduler's retries rest on it (chat.NewMessage.ID).
func TestTwoPostsOfOneIDPostOnce(t *testing.T) {
	pool, _ := testdb.New(t)
	adaID := uuid.NewV7()
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember})
	on := func(store chat.Store) *chat.Service {
		return chat.NewService(store, chattest.Accounts{adaID: true}, membackend.New())
	}
	plain := testdb.ChatStore(pool)
	chats := on(plain)
	rooms, lists := channels.New(chats, plain), history.New(chats, plain)
	general, err := rooms.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	store := testdb.NewStalled(pool)
	slow := on(store)
	in := chat.NewMessage{ID: uuid.NewV7(), Markdown: "once"}
	var wg sync.WaitGroup
	t.Cleanup(func() { store.Release(); wg.Wait() }) // also when the test stops early
	post := func(c *messages.Service) {
		wg.Go(func() {
			if m, err := c.Post(ada, general.ID, in); err != nil || m.ID != in.ID {
				t.Errorf("post: %+v, %v", m.ID, err)
			}
		})
	}
	post(messages.New(slow, store))
	<-store.Inserted
	post(messages.New(chats, plain))
	testdb.AwaitLockWait(t, pool, 1)
	store.Release()
	wg.Wait()
	if page, err := lists.Messages(ada, general.ID, uuid.UUID{}, 10); err != nil || len(page.Items) != 1 {
		t.Errorf("posted %d times: %v", len(page.Items), err)
	}
}

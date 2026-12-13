// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// A retry that starts while the first attempt is still in its
// transaction (a frozen process whose claim ran out) finds nothing
// posted, posts under the same id and waits on its primary key; when the
// first commits, the retry finds the message posted. One message, and the
// scheduled one is gone.
func TestAnOverlappingRetryPostsOnce(t *testing.T) {
	e := newEnv(t)
	general, err := e.parts.CreateChannel(e.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := e.service().Schedule(e.ada, scheduledmessages.NewScheduled{ChannelID: general.ID, Markdown: "once", SendAt: e.now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	store := testdb.NewStalled(e.pool)
	first := e.serviceOn(messages.New(e.chatOn(store), store))
	var wg sync.WaitGroup
	t.Cleanup(func() { store.Release(); wg.Wait() }) // also when the test stops early
	run := func(name string, s *scheduledmessages.Service) {
		wg.Go(func() {
			if _, err := s.RunDue(t.Context()); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	run("the first attempt", first)
	<-store.Inserted
	if _, err := e.pool.Pool().Exec(t.Context(), "UPDATE scheduledmessages.messages SET claimed_until = now() WHERE id = $1", m.ID); err != nil {
		t.Fatal(err)
	}
	run("the retry", e.service())
	testdb.AwaitLockWait(t, e.pool, 1)
	store.Release()
	wg.Wait()
	page, err := e.parts.Messages(e.ada, general.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 {
		t.Errorf("posted %d times: %v", len(page.Items), err)
	}
	if _, err := e.service().ScheduledMessage(e.ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("the message is not stored as sent: %v", err)
	}
}

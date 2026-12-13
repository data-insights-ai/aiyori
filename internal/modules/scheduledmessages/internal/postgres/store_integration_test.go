// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

type env struct {
	pool     *pgxbackend.Pool
	store    *postgres.Store
	accounts moduletest.Accounts
	chats    *chat.Service
	// parts is chat with the parts the tests set up and read with.
	parts chattest.Chats
	now   time.Time
	ada   context.Context
	adaID uuid.UUID
	// bob owns no channel: one a test makes an announcement channel.
	bob   context.Context
	bobID uuid.UUID
}

// newEnv is the module and chat on one test database as the app login.
// The service's clock, which the test moves, starts a day before the
// database's, which decides what is due: whatever the test schedules
// within that day is due at once.
func newEnv(t *testing.T) *env {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	e := &env{pool: pool, adaID: ada, bobID: bob, accounts: moduletest.NewAccounts(ada, bob), now: time.Now().Add(-24 * time.Hour).Truncate(time.Second)}
	chatStore := testdb.ChatStore(pool)
	e.chats = e.chatOn(chatStore)
	e.parts = chattest.WithParts(e.chats, chatStore)
	e.store = postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	e.ada = identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	e.bob = identity.WithPrincipal(t.Context(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	return e
}

func (e *env) chatOn(store chat.Store) *chat.Service {
	return chat.NewService(store, chattest.Accounts{e.adaID: true, e.bobID: true}, membackend.New(), chat.WithClock(func() time.Time { return e.now }))
}

// service is an instance of the module's service, as each api runs one.
func (e *env) service() *scheduledmessages.Service { return e.serviceOn(e.parts) }

func (e *env) serviceOn(chats scheduledmessages.Chat) *scheduledmessages.Service {
	return scheduledmessages.NewService(e.store, chats, e.parts, e.accounts,
		scheduledmessages.WithClock(func() time.Time { return e.now }), scheduledmessages.WithBatch(5))
}

// A message falls due by the database's clock and posts as its author;
// the one not due stays, and the summary, export and erasure count it.
func TestScheduledMessagesAgainstPostgreSQL(t *testing.T) {
	e := newEnv(t)
	s := e.service()
	general, err := e.parts.CreateChannel(e.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	root, _ := e.parts.Post(e.ada, general.ID, chat.NewMessage{Markdown: "root"})
	reply := scheduledmessages.NewScheduled{ChannelID: general.ID, ThreadRootID: root.ID, AlsoInChannel: true, Markdown: "later", SendAt: e.now.Add(time.Hour)}
	m, err := s.Schedule(e.ada, reply)
	if err != nil {
		t.Fatal(err)
	}
	soon := e.now.Add(30 * time.Minute)
	if _, err := s.UpdateScheduled(e.ada, m.ID, scheduledmessages.ScheduledChange{SendAt: &soon}); err != nil {
		t.Fatal(err)
	}
	// Due by the database's clock, a day after the service's: not yet.
	later, err := s.Schedule(e.ada, scheduledmessages.NewScheduled{ChannelID: general.ID, Markdown: "tomorrow", SendAt: e.now.Add(48 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	e.now = soon
	if n, err := s.RunDue(t.Context()); n != 1 || err != nil {
		t.Fatalf("run: %d, %v", n, err)
	}
	if list, _ := s.ScheduledMessages(e.ada, "", 0); len(list.Items) != 1 || list.Items[0].ID != later.ID {
		t.Errorf("sent stays: %+v", list.Items)
	}
	if replies, _ := e.parts.Replies(e.ada, root.ID, uuid.UUID{}, 10); len(replies.Items) != 1 || !replies.Items[0].AlsoInChannel {
		t.Errorf("replies: %+v", replies.Items)
	}
	if n, failed, err := e.store.CountOf(t.Context(), e.adaID, nil); n != 1 || failed != 0 || err != nil {
		t.Errorf("count: %d, %d, %v", n, failed, err)
	}
	if all, err := s.AllOf(t.Context(), e.adaID); err != nil || len(all) != 1 {
		t.Fatalf("export: %+v, %v", all, err)
	}
	if err := s.DeleteAllOf(t.Context(), e.adaID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.AllOf(t.Context(), e.adaID); len(all) != 0 {
		t.Errorf("after the erasure: %+v", all)
	}
}

func TestInstancesClaimDifferentMessages(t *testing.T) {
	e := newEnv(t)
	general, err := e.parts.CreateChannel(e.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	s := e.service()
	const due = 40
	for range due {
		if _, err := s.Schedule(e.ada, scheduledmessages.NewScheduled{ChannelID: general.ID, Markdown: "hi", SendAt: e.now.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	e.now = e.now.Add(time.Minute)
	var wg sync.WaitGroup
	for range 4 {
		instance := e.service()
		wg.Go(func() {
			if _, err := instance.RunDue(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	page, err := e.parts.Messages(e.ada, general.ID, uuid.UUID{}, 200)
	if err != nil || len(page.Items) != due {
		t.Errorf("posted %d of %d: %v", len(page.Items), due, err)
	}
}

// keepAssistantTasks keeps, as the work login, two due follow-ups of bot
// (Bob's assistant), Ada's first, then Bob's, a follow-up of another

// A message's files are stored with it, outlive chat's purge of uploads
// until its time and are posted with it.
func TestScheduledFilesAgainstPostgreSQL(t *testing.T) {
	e := newEnv(t)
	s := e.service()
	general, err := e.parts.CreateChannel(e.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	file, err := e.parts.Upload(e.ada, general.ID, chat.Upload{Name: "plan.txt", Body: strings.NewReader("plan")})
	if err != nil {
		t.Fatal(err)
	}
	sendAt := e.now.Add(2 * time.Hour)
	m, err := s.Schedule(e.ada, scheduledmessages.NewScheduled{
		ChannelID: general.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{file.ID}, SendAt: sendAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.ScheduledMessage(e.ada, m.ID); err != nil || len(got.AttachmentIDs) != 1 || got.AttachmentIDs[0] != file.ID {
		t.Fatalf("stored: %+v, %v", got, err)
	}
	// A day after the upload, an hour before what the purge counts from.
	e.now = sendAt.Add(23 * time.Hour)
	if _, err := e.parts.PurgeAttachments(t.Context(), 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RunDue(t.Context()); n != 1 || err != nil {
		t.Fatalf("run: %d, %v", n, err)
	}
	page, _ := e.parts.Messages(e.ada, general.ID, uuid.UUID{}, 10)
	if len(page.Items) != 1 || len(page.Items[0].Attachments) != 1 {
		t.Errorf("posted: %+v", page.Items)
	}
}

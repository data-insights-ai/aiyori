// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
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
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/postgres"
)

// A reminder falls due by the database's clock, once; one of an action
// item counts apart from the person's own; the export reads them and the
// erasure deletes them. The service's clock, which the test moves,
// starts a day before the database's.
func TestRemindersAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	adaID := uuid.NewV7()
	now := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	chatStore := testdb.ChatStore(pool)
	chats := chat.NewService(chatStore, chattest.Accounts{adaID: true}, membackend.New())
	rooms := channels.New(chats, chatStore)
	posts := messages.New(chats, chatStore)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	s := reminders.NewService(store, chats, moduletest.NewAccounts(adaID), reminders.WithClock(func() time.Time { return now }))
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember})
	general, err := rooms.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	root, _ := posts.Post(ada, general.ID, chat.NewMessage{Markdown: "root"})
	r, err := s.Remind(ada, reminders.NewReminder{MessageID: root.ID, Text: "look", RemindAt: now.Add(30 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.RunDue(t.Context()); n != 1 || err != nil {
		t.Fatalf("run: %d, %v", n, err)
	}
	if n, err := s.RunDue(t.Context()); n != 0 || err != nil {
		t.Fatalf("run again: %d, %v", n, err)
	}
	if got, _ := s.Reminder(ada, r.ID); !got.Due() || got.MessageID != root.ID {
		t.Errorf("reminder: %+v", got)
	}
	if n, err := s.DueCount(ada); n != 1 || err != nil {
		t.Errorf("due: %d, %v", n, err)
	}
	item, err := s.RemindOf(ada, adaID, reminders.NewReminder{MessageID: root.ID, RemindAt: now.Add(time.Hour)})
	if err != nil || !item.ForItem {
		t.Fatalf("remind of = %+v, %v", item, err)
	}
	own, _ := store.CountReminders(t.Context(), adaID)
	items, _ := store.CountItemReminders(t.Context(), adaID)
	if own != 1 || items != 1 {
		t.Errorf("counts own %d, items %d", own, items)
	}
	if all, err := s.AllOf(t.Context(), adaID); len(all) != 2 || err != nil {
		t.Fatalf("export: %+v, %v", all, err)
	}
	if err := s.DeleteAllOf(t.Context(), adaID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.AllOf(t.Context(), adaID); len(all) != 0 {
		t.Errorf("after the erasure: %+v", all)
	}
}

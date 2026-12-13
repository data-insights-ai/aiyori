// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"strings"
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
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestStatisticsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) // a Monday
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New(),
		chat.WithClock(func() time.Time { return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	uploads := files.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleAdmin})
	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "last week"}); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 7)
	for _, text := range []string{"one", "two"} {
		if _, err := posts.Post(asAda, c.ID, chat.NewMessage{Markdown: text}); err != nil {
			t.Fatal(err)
		}
	}
	// Private conversations stay out of the statistics.
	hidden, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Post(asAda, hidden.ID, chat.NewMessage{Markdown: "hidden"}); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Upload(asAda, hidden.ID, chat.Upload{Name: "b.txt", ContentType: "text/plain", Body: strings.NewReader("hidden")}); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Upload(asAda, c.ID, chat.Upload{Name: "a.txt", ContentType: "text/plain", Body: strings.NewReader("abcd")}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	st, err := statistics.New(service, store, chattest.Accounts{ada: true}).Statistics(asAda, 3)
	if err != nil || len(st.Weeks) != 3 {
		t.Fatalf("statistics %+v, %v", st, err)
	}
	if w := st.Weeks; w[0].Messages != 0 || w[1].Messages != 1 || w[2].Messages != 2 || w[2].Authors != 1 || w[2].UploadedBytes != 4 || st.StoredBytes != 10 {
		t.Errorf("weeks %+v, stored %d", w, st.StoredBytes)
	}
}

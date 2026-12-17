// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package statistics_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestStatisticsAreAggregatesForAdmins(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "team", chat.KindPublic)
	h.Now = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) // a Monday
	h.Post(ada, c.ID, "last week")
	h.Now = h.Now.AddDate(0, 0, 7)
	h.Post(ada, c.ID, "this week")
	h.Post(ada, c.ID, "again")
	h.Upload(ada, c.ID, "a.txt", "abc")
	h.Now = h.Now.Add(time.Hour)
	if _, err := h.service.Statistics(ada, 2); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("member: %v", err)
	}
	admin, _ := h.Person(identity.RoleAdmin)
	st, err := h.service.Statistics(admin, 2)
	if err != nil || len(st.Weeks) != 2 {
		t.Fatalf("statistics %+v, %v", st, err)
	}
	last, this := st.Weeks[0], st.Weeks[1]
	if !last.Start.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)) || last.Messages != 1 || this.Messages != 2 || this.Authors != 1 ||
		this.UploadedBytes != 3 || st.StoredBytes != 3 || this.Members != 2 {
		t.Errorf("weeks %+v, stored %d", st.Weeks, st.StoredBytes)
	}
	if _, err := h.service.Statistics(admin, statistics.MaxWeeks+1); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("too many weeks: %v", err)
	}
}

func TestStatisticsCountPeopleInPublicChannelsOnly(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	accounts := assistants.AssistantAccounts{Accounts: chattest.Accounts{ada: true, bot: true}, Assistants: map[uuid.UUID]bool{bot: true}}
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	store := chattest.NewStore()
	service := chat.NewService(store, accounts, membackend.New(), chat.WithClock(func() time.Time { return now }))
	posts := messages.New(service, store)
	stats := statistics.New(service, store, accounts)
	rooms := channels.New(service, store)
	as := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role})
	}
	public, err := rooms.CreateChannel(as(ada, identity.RoleAdmin), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	private, err := rooms.CreateChannel(as(ada, identity.RoleAdmin), channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(as(ada, identity.RoleAdmin), public.ID, bot); err != nil {
		t.Fatal(err)
	}
	for _, post := range []struct {
		author  uuid.UUID
		channel uuid.UUID
	}{{ada, public.ID}, {bot, public.ID}, {ada, private.ID}, {ada, private.ID}} {
		if _, err := posts.Post(as(post.author, identity.RoleMember), post.channel, chat.NewMessage{Markdown: "hi"}); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(time.Hour)
	st, err := stats.Statistics(as(ada, identity.RoleAdmin), 1)
	if err != nil || st.Weeks[0].Messages != 2 || st.Weeks[0].Authors != 1 {
		t.Errorf("statistics %+v, %v", st, err)
	}
}

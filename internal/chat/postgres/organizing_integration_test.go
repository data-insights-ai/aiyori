// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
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
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Statuses, pins, saves, who shares a conversation and the size of one against the real schema, as the app
// login.
func TestOrganizingAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, carla := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, carla: true}, membackend.New(), chat.WithClock(func() time.Time { return now }))
	marks := organizing.New(service, store)
	live := presence.New(service, store, presence.WithLive(presencetest.NewLive(func() time.Time { return now }), &presencetest.Publisher{}))
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}

	until := now.Add(time.Hour)
	if _, err := live.SetStatus(as(ada), presence.NewStatus{Emoji: "🎧", Text: "Focus", Until: &until}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Second) // one status change per five seconds
	if _, err := live.SetStatus(as(ada), presence.NewStatus{Emoji: "🍕"}); err != nil {
		t.Fatalf("replace status: %v", err)
	}
	list, err := live.ListPresence(as(bob), []uuid.UUID{ada})
	if err != nil || len(list) != 1 || list[0].Status == nil || list[0].Status.Emoji != "🍕" || list[0].Status.Until != nil {
		t.Errorf("bob sees ada as %+v, %v", list, err)
	}
	now = now.Add(5 * time.Second)
	if err := live.ClearStatus(as(ada)); err != nil {
		t.Fatal(err)
	}
	pinsAndSaves(t, messages.New(service, store), channels.New(service, store), marks, live, store, as, ada, bob, carla)
}

func pinsAndSaves(
	t *testing.T, posts *messages.Service, rooms *channels.Service, marks *organizing.Service, live *presence.Service, store *postgres.Store,
	as func(uuid.UUID) context.Context, ada, bob, carla uuid.UUID,
) {
	t.Helper()
	general, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Join(as(bob), general.ID); err != nil {
		t.Fatal(err)
	}
	m, err := posts.Post(as(bob), general.ID, chat.NewMessage{Markdown: "pin me"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := marks.Pin(as(ada), m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if pins, err := marks.Pins(as(carla), general.ID); err != nil || len(pins) != 1 || pins[0].Message.Markdown != "pin me" || pins[0].PinnedBy != ada {
		t.Errorf("pins %+v, %v", pins, err)
	}
	if err := marks.Unpin(as(bob), m.ID); err != nil {
		t.Fatal(err)
	}

	if err := marks.Save(as(carla), m.ID); err != nil {
		t.Fatal(err)
	}
	if saved, err := marks.SavedMessages(as(carla), uuid.UUID{}, 0); err != nil || len(saved.Items) != 1 || saved.Items[0].Message.Markdown != "pin me" {
		t.Errorf("saved %+v, %v", saved, err)
	}
	if err := marks.Unsave(as(carla), m.ID); err != nil {
		t.Fatal(err)
	}

	presenceAndSize(t, live, store, as, general.ID, ada, bob, carla)
}

// presenceAndSize checks who sees whose presence and that #general, of two
// members, is not large.
func presenceAndSize(t *testing.T, live *presence.Service, store *postgres.Store, as func(uuid.UUID) context.Context, general, ada, bob, carla uuid.UUID) {
	t.Helper()
	// Carla reads #general but is no member: she sees only her own presence.
	everyone := []uuid.UUID{ada, bob, carla}
	present := func(as context.Context) (n int) {
		list, err := live.ListPresence(as, everyone)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range list {
			if v.Presence != "" {
				n++
			}
		}
		return n
	}
	if n := present(as(carla)); n != 1 {
		t.Errorf("carla sees the presence of %d", n)
	}
	if n := present(as(ada)); n != 2 {
		t.Errorf("ada sees the presence of %d", n)
	}
	// A key limited to channels shares only those (ADR 0009).
	got, err := store.SharingWith(t.Context(), ada, []uuid.UUID{bob}, presence.Reach{Limited: true, Channels: []uuid.UUID{general}})
	if err != nil || !slices.Equal(got, []uuid.UUID{bob}) {
		t.Errorf("sharing #general: %v, %v", got, err)
	}
	for name, reach := range map[string]presence.Reach{
		"another channel": {Limited: true, Channels: []uuid.UUID{uuid.NewV7()}},
		"no channels":     {Limited: true, Channels: []uuid.UUID{}},
		"nil channels":    {Limited: true},
	} {
		if got, err := store.SharingWith(t.Context(), ada, []uuid.UUID{bob}, reach); err != nil || len(got) != 0 {
			t.Errorf("sharing within %s: %v, %v", name, got, err)
		}
	}
	if got, err := store.SharingWith(t.Context(), ada, []uuid.UUID{bob}, presence.Reach{}); err != nil || !slices.Equal(got, []uuid.UUID{bob}) {
		t.Errorf("sharing anywhere: %v, %v", got, err)
	}
	if large, err := store.Large(t.Context(), general); err != nil || large {
		t.Errorf("a conversation of two is large: %t, %v", large, err)
	}
}

// Deleting a pinned message drops its pin in the same transaction, so it
// no longer counts toward organizing.MaxPins.
func TestDeletingAPinnedMessageDropsItsPin(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	marks := organizing.New(service, store)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(ctx, channels.NewChannel{Name: "pins", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	m, err := posts.Post(ctx, c.ID, chat.NewMessage{Markdown: "pinned"})
	if err != nil {
		t.Fatal(err)
	}
	if err := marks.Pin(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := posts.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := store.CountPins(ctx, c.ID); err != nil || n != 0 {
		t.Errorf("pins after the delete: %d, %v", n, err)
	}
}

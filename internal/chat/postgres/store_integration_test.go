// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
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
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The service's flows against the real schema, as the app login: every
// query, constraint and grant they need.
func TestChatFlowsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { return time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC) }))
	rooms := channels.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})

	general, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.CreateChannel(asBob, channels.NewChannel{Name: "general", Kind: chat.KindPrivate}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("taken name: %v", err)
	}
	if _, err := rooms.Join(asBob, general.ID); err != nil {
		t.Fatal(err)
	}
	topic, archived := "All of us", false
	if _, err := rooms.UpdateChannel(asAda, general.ID, channels.ChannelChange{Topic: &topic, Archived: &archived}); err != nil {
		t.Errorf("update: %v", err)
	}
	direct, err := rooms.OpenDirect(asAda, []uuid.UUID{bob})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := rooms.OpenDirect(asBob, []uuid.UUID{ada}); err != nil || again.ID != direct.ID {
		t.Errorf("direct again: %v, %v", again.ID, err)
	}
	mine, err := rooms.MyChannels(asBob, uuid.UUID{}, 0, nil)
	if err != nil || len(mine.Items) != 2 {
		t.Errorf("bob's channels: %+v, %v", mine.Items, err)
	}
	asBobsKey := chattest.LimitedKey(asBob, direct.ID)
	if mine, err := rooms.MyChannels(asBobsKey, uuid.UUID{}, 0, nil); err != nil || len(mine.Items) != 1 || mine.Items[0].ID != direct.ID {
		t.Errorf("bob's channels through a key limited to the direct one: %+v, %v", mine.Items, err)
	}
	if public, err := rooms.Directory(asBobsKey, channels.DirectoryQuery{}); err != nil || len(public.Items) != 0 {
		t.Errorf("the directory through a key limited to the direct one: %+v, %v", public.Items, err)
	}
	nobody := uuid.NewV7()
	if shared, err := rooms.MyChannels(asBob, uuid.UUID{}, 0, &nobody); err != nil || len(shared.Items) != 1 || shared.Items[0].ID != general.ID {
		t.Errorf("bob's channels another account reads too: %+v, %v (want only the public one)", shared.Items, err)
	}

	messagesAgainstPostgreSQL(t, service, messages.New(service, store), history.New(service, store), asAda, asBob, general.ID, direct.ID)
	if err := rooms.RemoveMember(asBob, general.ID, bob); err != nil {
		t.Errorf("leave: %v", err)
	}
}

func messagesAgainstPostgreSQL(
	t *testing.T, service *chat.Service, posts *messages.Service, lists *history.Service, asAda, asBob context.Context, general, direct uuid.UUID,
) {
	t.Helper()
	m, err := posts.Post(asAda, general, chat.NewMessage{Markdown: "first draft"})
	if err != nil {
		t.Fatal(err)
	}
	editsAtOnce(t, posts, asAda, m.ID)
	history, err := lists.History(asBob, m.ID)
	if err != nil || len(history) != 5 {
		t.Errorf("history after concurrent edits: %d, %v", len(history), err)
	}
	other, _ := posts.Post(asBob, direct, chat.NewMessage{Markdown: "psst"})
	bodies, err := service.Bodies(context.Background(), general, []uuid.UUID{m.ID, other.ID})
	if err != nil || len(bodies) != 1 {
		t.Errorf("bodies across channels: %v, %v", bodies, err)
	}
	if err := posts.Delete(asAda, m.ID); err != nil {
		t.Fatal(err)
	}
	page, err := lists.Messages(asBob, general, uuid.UUID{}, 0)
	if items := talk(page.Items); err != nil || len(items) != 1 || !items[0].Deleted() || items[0].Markdown != "" {
		t.Errorf("after delete: %+v, %v", page.Items, err)
	}
}

// editsAtOnce edits one message four times in parallel; the row lock
// gives each edit its own version number.
func editsAtOnce(t *testing.T, posts *messages.Service, ctx context.Context, id uuid.UUID) {
	t.Helper()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := posts.Edit(ctx, id, new("final draft")); err != nil {
				t.Errorf("edit: %v", err)
			}
		})
	}
	wg.Wait()
}

// An edit and a delete at the same moment leave no text behind: the delete
// waits for the edit's lock and removes its version too, or the edit
// finds the message deleted.
func TestADeleteRacingAnEditLeavesNoText(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "race", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		m, err := posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = posts.Edit(asAda, m.ID, new("still secret")) }) // it may find the message deleted
		wg.Go(func() {
			if err := posts.Delete(asAda, m.ID); err != nil {
				t.Errorf("delete: %v", err)
			}
		})
		wg.Wait()
		var left int
		if err := pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM chat.message_versions WHERE message_id = $1", m.ID).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left != 0 {
			t.Fatalf("%d versions left after delete", left)
		}
	}
}

// Events go into the outbox with their change, as the app login: written
// when it commits, gone when it rolls back, refused outside a transaction.
func TestEventsCommitWithTheirChange(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := context.Background()
	woken := 0
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
	ev := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(uuid.NewV7()), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7()}
	if err := store.Emit(ctx, ev); err == nil {
		t.Error("an event outside a transaction was written")
	}
	if err := store.InTx(ctx, func(ctx context.Context, tx chat.Store) error { return tx.Emit(ctx, ev) }); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("the change failed")
	if err := store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		if err := tx.Emit(ctx, ev); err != nil {
			return err
		}
		return failed
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	var count int
	var routingKey, payload string
	err := pool.Pool().QueryRow(ctx, "SELECT count(*), min(routing_key), min(payload::text) FROM outbox.outbox_entries").Scan(&count, &routingKey, &payload)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || routingKey != ev.Topic || woken != 1 {
		t.Errorf("%d entries (want 1), routing key %q, relay woken %d times", count, routingKey, woken)
	}
	if !strings.Contains(payload, ev.MessageID.String()) || strings.Contains(payload, "markdown") {
		t.Errorf("payload %s", payload)
	}
}

// talk leaves out the system lines a channel's changes post
// (docs/explanation/system-messages.md), for checks of its messages.
func talk(items []chat.MessageView) []chat.MessageView {
	return slices.DeleteFunc(slices.Clone(items), func(m chat.MessageView) bool { return m.System != nil })
}

// The lookups that ask about a few people of a channel, or only how large
// it is, however many members it has; a channel that is gone has none.
func TestMemberLookupsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	ctx := t.Context()
	asAda := identity.WithPrincipal(ctx, identity.Principal{UserID: ada, Role: identity.RoleMember})
	general, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Join(identity.WithPrincipal(ctx, identity.Principal{UserID: bob, Role: identity.RoleMember}), general.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := store.MembersAmong(ctx, general.ID, []uuid.UUID{bob, uuid.NewV7()}); err != nil || !slices.Equal(got, []uuid.UUID{bob}) {
		t.Errorf("MembersAmong = %v, %v, want bob alone", got, err)
	}
	if got, err := store.MembersAmong(ctx, uuid.NewV7(), []uuid.UUID{bob}); err != nil || len(got) != 0 {
		t.Errorf("MembersAmong of a channel that is gone = %v, %v", got, err)
	}
	if got, err := service.OwnerIDs(ctx, general.ID); err != nil || !slices.Equal(got, []uuid.UUID{ada}) {
		t.Errorf("OwnerIDs = %v, %v, want ada alone", got, err)
	}
	for most, want := range map[int]int{1: 1, 10: 2} {
		if n, err := service.MemberCount(ctx, general.ID, most); err != nil || n != want {
			t.Errorf("MemberCount up to %d = %d, %v, want %d", most, n, err, want)
		}
	}
	if n, err := service.MemberCount(ctx, uuid.NewV7(), 10); err != nil || n != 0 {
		t.Errorf("MemberCount of a channel that is gone = %d, %v", n, err)
	}
}

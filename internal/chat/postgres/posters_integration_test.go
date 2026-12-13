// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A channel's posting mode and poster list, as the app login: the mode
// and reader settings stored and read back, the list kept in the order
// named across a replace, a group and an erased account leaving every
// list, the export naming the channels, and a reader refused.
func TestAnnouncementChannelsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, carla := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	groupID := uuid.NewV7()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, carla: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	service.SetGroups(chattest.Groups{groupID: {carla}})
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	news := must(rooms.CreateChannel(as(ada), channels.NewChannel{Name: "news", Kind: chat.KindPrivate}))(t)
	for _, id := range []uuid.UUID{bob, carla} {
		must(rooms.AddMember(as(ada), news.ID, id))(t)
	}
	if got := must(service.Channel(as(ada), news.ID))(t); got.Posting != chat.DefaultPosting() {
		t.Errorf("a new channel: %+v", got.Posting)
	}
	must(rooms.UpdateChannel(as(ada), news.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement), ReaderReactions: new(false)}))(t)
	if got := must(service.Channel(as(bob), news.ID))(t); got.Posting != (chat.Posting{Mode: chat.PostingAnnouncement, ReaderReplies: true}) || got.MayPost {
		t.Errorf("read back: %+v, may post %v", got.Posting, got.MayPost)
	}

	account := chat.Poster{Kind: chat.PosterAccount, ID: bob}
	group := chat.Poster{Kind: chat.PosterGroup, ID: groupID}
	must(rooms.SetPosters(as(ada), news.ID, []chat.Poster{account}))(t)
	if got := must(rooms.SetPosters(as(ada), news.ID, []chat.Poster{group, account}))(t); !slices.Equal(got, []chat.Poster{account, group}) {
		t.Errorf("the list keeps the order named: %+v", got)
	}
	must(posts.Post(as(bob), news.ID, chat.NewMessage{Markdown: "named"}))(t)
	must(posts.Post(as(carla), news.ID, chat.NewMessage{Markdown: "through the group"}))(t)
	if d := must(store.PersonalData(context.Background(), bob))(t); len(d.Posting) != 1 || d.Posting[0].ChannelID != news.ID {
		t.Errorf("export: %+v", d.Posting)
	}

	if err := store.InTx(context.Background(), func(ctx context.Context, tx chat.Store) error {
		for _, p := range []chat.Poster{group, account} {
			gone, err := tx.(channels.Store).ForgetPoster(ctx, p)
			if err != nil {
				return err
			}
			if !slices.Equal(gone, []uuid.UUID{news.ID}) {
				t.Errorf("channels of %v: %v", p, gone)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := must(service.Posters(as(ada), news.ID))(t); len(got) != 0 {
		t.Errorf("after the group and the account went: %+v", got)
	}
	if _, err := posts.Post(as(carla), news.ID, chat.NewMessage{Markdown: "no more"}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader: %v", err)
	}
}

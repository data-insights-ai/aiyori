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
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A channel's description, kind and default, the default channels a new
// person joins and a channel's files by kind, as the app login.
func TestChannelSettingsAndFilesAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	admin, carla := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{admin: true, carla: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	uploads := files.New(service, store)
	asAdmin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: admin, Role: identity.RoleAdmin})
	asCarla := identity.WithPrincipal(context.Background(), identity.Principal{UserID: carla, Role: identity.RoleMember})
	general := must(rooms.CreateChannel(asAdmin, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	plans := must(rooms.CreateChannel(asAdmin, channels.NewChannel{Name: "plans", Kind: chat.KindPublic}))(t)

	on, private := true, chat.KindPrivate
	v := must(rooms.UpdateChannel(asAdmin, general.ID, channels.ChannelChange{Description: new("For everyone"), Default: &on}))(t)
	if v.Description != "For everyone" || !v.Default {
		t.Errorf("general: %+v", v)
	}
	must(rooms.UpdateChannel(asAdmin, plans.ID, channels.ChannelChange{Default: &on}))(t)
	if v := must(rooms.UpdateChannel(asAdmin, plans.ID, channels.ChannelChange{Kind: &private}))(t); v.Kind != chat.KindPrivate || v.Default {
		t.Errorf("plans made private: %+v", v)
	}
	if got := must(service.Channel(asAdmin, general.ID))(t); got.Description != "For everyone" || !got.Default {
		t.Errorf("general read back: %+v", got)
	}

	if err := rooms.JoinDefaults(context.Background(), carla); err != nil {
		t.Fatal(err)
	}
	if mine := must(rooms.MyChannels(asCarla, uuid.UUID{}, 0, nil))(t); len(mine.Items) != 1 || mine.Items[0].ID != general.ID {
		t.Errorf("carla's channels: %+v", mine.Items)
	}

	for _, f := range []struct{ name, contentType, body string }{
		{"a.png", "image/png", "xx"}, {"b.txt", "text/plain; charset=utf-8", "xxx"}, {"c.zip", "application/zip", "x"},
	} {
		up := must(uploads.Upload(asAdmin, general.ID, chat.Upload{Name: f.name, ContentType: f.contentType, Body: strings.NewReader(f.body)}))(t)
		must(posts.Post(asAdmin, general.ID, chat.NewMessage{AttachmentIDs: []uuid.UUID{up.ID}}))(t)
	}
	// Each order, a file a page, the cursor carrying the place.
	pages := func(q files.FileQuery) string { return pagedFileNames(t, uploads, asCarla, general.ID, q) }
	for q, want := range map[files.FileQuery]string{
		{}:                         "c.zip,b.txt,a.png",
		{Sort: files.SortByName}:   "a.png,b.txt,c.zip",
		{Sort: files.SortBySize}:   "b.txt,a.png,c.zip",
		{Kind: files.FileDocument}: "b.txt",
		{Text: "_"}:                "",
		{Text: "TXT"}:              "b.txt",
	} {
		if got := pages(q); got != want {
			t.Errorf("%+v: %s, want %s", q, got, want)
		}
	}
}

// pagedFileNames pages through a channel's files one at a time, as q asks.
func pagedFileNames(t *testing.T, uploads *files.Service, ctx context.Context, channelID uuid.UUID, q files.FileQuery) string {
	t.Helper()
	var out []string
	q.Limit = 1
	for range 5 {
		page := must(uploads.Files(ctx, channelID, q))(t)
		for _, f := range page.Items {
			out = append(out, f.Name)
		}
		if page.Next == "" {
			break
		}
		q.Cursor = page.Next
	}
	return strings.Join(out, ",")
}

// A rename and "make private" at once: both hold, whichever writes last.
// Each change applies to the channel as the other left it, not as it was
// read before; else the rename would write "public" back.
func TestConcurrentChannelChangesKeepEachOther(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	rooms := channels.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)

	// Both changes read the channel, then wait for this lock; they go on together.
	hold, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(context.Background()) //nolint:errcheck // rolled back below
	if _, err := hold.Exec(t.Context(), "SELECT 1 FROM chat.channels WHERE id = $1 FOR UPDATE", c.ID); err != nil {
		t.Fatal(err)
	}
	private := chat.KindPrivate
	errs := make(chan error, 2)
	for _, change := range []channels.ChannelChange{{Name: new("announcements")}, {Kind: &private}} {
		go func() {
			_, err := rooms.UpdateChannel(asAda, c.ID, change)
			errs <- err
		}()
	}
	testdb.AwaitLockWait(t, pool, 2)
	if err := hold.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if got := must(service.Channel(asAda, c.ID))(t); got.Kind != chat.KindPrivate || got.Name != "announcements" {
		t.Errorf("after both: %s #%s", got.Kind, got.Name)
	}
}

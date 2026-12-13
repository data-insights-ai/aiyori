// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Uploads, attaching, listing and deleting against the real schema, as
// the app login, and the purge as the work role's.
func TestAttachmentFlowsAgainstPostgreSQL(t *testing.T) {
	pool, name := testdb.New(t)
	ada := uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	blobs := membackend.New()
	clock := func() time.Time { return now }
	service, uploads, rooms, lists := filesOn(pool, chattest.Accounts{ada: true}, blobs, clock)
	_, purger, _, _ := filesOn(testdb.Pool(t, name, "aiyori_work"), chattest.Accounts{ada: true}, blobs, clock)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	general, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	upload := func(name string) chat.Attachment {
		t.Helper()
		a, err := uploads.Upload(asAda, general.ID, chat.Upload{Name: name, ContentType: "text/plain", Body: strings.NewReader(name)})
		if err != nil {
			t.Fatalf("upload %s: %v", name, err)
		}
		return a
	}
	first, second, free, forgotten := upload("a.txt"), upload("b.txt"), upload("c.txt"), upload("d.txt")

	m, err := service.Post(asAda, general.ID, chat.NewMessage{Markdown: "", AttachmentIDs: []uuid.UUID{first.ID}})
	if err != nil || len(m.Attachments) != 1 {
		t.Fatalf("post: %+v, %v", m, err)
	}
	if _, err := service.Edit(asAda, m.ID, new("with text"), second.ID); err != nil {
		t.Fatalf("edit: %v", err)
	}
	page, err := lists.Messages(asAda, general.ID, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Attachments) != 2 || page.Items[0].Markdown != "with text" ||
		page.Items[0].Attachments[1].Size != int64(len("b.txt")) {
		t.Fatalf("list: %+v, %v", page.Items, err)
	}
	if got := download(t, asAda, uploads, second.ID); got != "b.txt" {
		t.Errorf("download: %q", got)
	}
	if err := uploads.DeleteUpload(asAda, free.ID); err != nil {
		t.Errorf("delete upload: %v", err)
	}

	now = now.Add(2 * time.Hour)
	if n, err := purger.PurgeAttachments(asAda, time.Hour); err != nil || n != 2 {
		t.Errorf("purge free and forgotten: %d, %v", n, err)
	}
	if _, _, err := uploads.Download(asAda, forgotten.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a purged upload: %v", err)
	}
	if err := service.Delete(asAda, m.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := purger.PurgeAttachments(asAda, time.Hour); err != nil || n != 2 || blobs.Len() != 0 {
		t.Errorf("purge the deleted message's files: %d, %v, %d blobs", n, err, blobs.Len())
	}
}

func download(t *testing.T, ctx context.Context, uploads *files.Service, id uuid.UUID) string {
	t.Helper()
	_, body, err := uploads.Download(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close() //nolint:errcheck // read-only
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// filesOn is chat's core and its files on pool, with accounts, blobs and
// clock.
func filesOn(
	pool *pgxbackend.Pool, accounts chat.Accounts, blobs chat.BlobStore, clock func() time.Time,
) (*messages.Service, *files.Service, *channels.Service, *history.Service) {
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	core := chat.NewService(store, accounts, blobs, chat.WithClock(clock))
	return messages.New(core, store), files.New(core, store), channels.New(core, store), history.New(core, store)
}

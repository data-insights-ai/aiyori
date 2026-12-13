// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An imported message keeps its mark, author, time and edit, is found by
// search and goes with retention by its own time, as the app login.
func TestAnImportedMessageIsSearchedAndExpiredInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	now := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New(), chat.WithClock(func() time.Time { return now }))
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town-square", CreatedBy: ada, CreatedAt: now}
	if _, err := importing.New(service, store).ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := importing.New(service, store).ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: ada, Owner: true}}, now); err != nil {
		t.Fatal(err)
	}
	at, edited := now.AddDate(-2, 0, 0), now.AddDate(-2, 0, 1)
	old := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: ada, CreatedAt: at, EditedAt: &edited, Markdown: "quarterly roadmap"}
	if res, err := importing.New(service, store).ImportMessage(t.Context(), old); err != nil || !res.Created {
		t.Fatalf("import: %+v, %v", res, err)
	}
	got := must(service.Message(asAda, old.ID))(t)
	if !got.Imported || !got.CreatedAt.Equal(at) || got.EditedAt == nil || !got.EditedAt.Equal(edited) {
		t.Errorf("read back %+v", got)
	}
	if ids := hitIDs(t, search.New(service, store), asAda, "roadmap"); !slices.Equal(ids, []uuid.UUID{old.ID}) {
		t.Errorf("search found %v", ids)
	}
	if n, err := records.New(service, store).ExpireMessages(t.Context(), records.Expiry{Before: now.AddDate(-1, 0, 0)}); err != nil || n != 1 {
		t.Errorf("expired %d, %v", n, err)
	}
}
